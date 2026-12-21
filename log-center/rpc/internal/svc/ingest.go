package svc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/segmentio/kafka-go"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"oa.98ent.com/p9/log-center/internal/catalog"
	"oa.98ent.com/p9/log-center/internal/ingest"
	"oa.98ent.com/p9/log-center/rpc/internal/report"
)

type kafkaPublisher struct {
	writer *kafka.Writer
	slots  chan struct{}
	mu     sync.Mutex
	active sync.WaitGroup
	closed bool
}

func (p *kafkaPublisher) WriteMessages(ctx context.Context, messages ...kafka.Message) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return status.Error(codes.Unavailable, "ingest is draining")
	}
	select {
	case p.slots <- struct{}{}:
		p.active.Add(1)
		p.mu.Unlock()
	default:
		p.mu.Unlock()
		return status.Error(codes.ResourceExhausted, "Kafka publisher is saturated")
	}
	defer func() { <-p.slots; p.active.Done() }()
	return p.writer.WriteMessages(ctx, messages...)
}

func (p *kafkaPublisher) stop() <-chan struct{} {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	done := make(chan struct{})
	go func() {
		p.active.Wait()
		close(done)
	}()
	return done
}

type ingestRuntime struct {
	doris           *ingest.Doris
	memory          *ingest.MemoryQueue
	reader          *kafka.Reader
	publisher       *kafkaPublisher
	stopFetch       context.CancelFunc
	stopWork        context.CancelFunc
	done            chan struct{}
	shutdownTimeout time.Duration
}

func (s *ServiceContext) openIngest(dorisDSN string) error {
	c := s.Config.Ingest
	r := &ingestRuntime{shutdownTimeout: c.ShutdownTimeout}
	s.ingest = r
	startup, cancel := context.WithTimeout(context.Background(), c.OperationTimeout)
	defer cancel()
	var err error
	// 审计目录复用事件存储的 MongoDB Client，服务退出时统一关闭连接池。
	directory := catalog.NewMongoRepository(s.mongo.Database())
	if err := directory.EnsureIndexes(startup); err != nil {
		return fmt.Errorf("initialize audit catalog indexes (%T)", err)
	}
	if err := directory.SeedDefaults(startup); err != nil {
		return fmt.Errorf("register audit catalog defaults (%T)", err)
	}
	r.doris, err = ingest.OpenDorisWithPool(startup, dorisDSN, c.DorisPoolSettings())
	if err != nil {
		return err
	}
	if err := r.doris.Probe(startup); err != nil {
		return errors.New("cannot probe Doris ingest schema")
	}
	enrichment, err := ingest.LoadEnrichment(c.EnrichmentFile)
	if err != nil {
		return err
	}

	var publisher report.Publisher
	var reader ingest.Reader
	kafkaMode := c.Mode == "kafka"
	timeout := c.OperationTimeout
	if kafkaMode {
		k := c.Kafka
		kafkaClient := &kafka.Client{Addr: kafka.TCP(k.Brokers...), Timeout: c.OperationTimeout}
		if err := ensureIngestTopic(startup, kafkaClient, k.Topic); err != nil {
			return err
		}
		r.publisher = &kafkaPublisher{writer: report.NewKafkaWriter(k.Brokers, k.Topic), slots: make(chan struct{}, k.PublishConcurrency)}
		r.reader = kafka.NewReader(kafka.ReaderConfig{Brokers: k.Brokers, Topic: k.Topic, GroupID: k.GroupID,
			StartOffset: kafka.FirstOffset, CommitInterval: 0, QueueCapacity: c.BatchSize, MaxWait: c.FlushInterval})
		publisher, reader, timeout = r.publisher, r.reader, k.PublishTimeout
	} else {
		r.memory = ingest.NewMemoryQueue(c.Memory.QueueCapacity)
		publisher, reader = r.memory, r.memory
	}
	s.reporting, err = report.New(s.Events, publisher, s.Config.Reporting.SigningKey, timeout)
	if err != nil {
		return err
	}
	cachedDirectory := catalog.NewCache(directory, c.CatalogTTL)
	worker := ingest.NewDualConsumer(reader, kafkaMode, s.mongo, r.doris, cachedDirectory, ingest.Settings{
		BatchSize: c.BatchSize, BatchWait: c.FlushInterval, RetryDelay: c.RetryDelay,
		OperationTimeout: c.OperationTimeout, Enrichment: enrichment,
	}, c.MaxRetryDelay)
	work, stopWork := context.WithCancel(context.Background())
	fetch, stopFetch := context.WithCancel(work)
	r.stopFetch, r.stopWork = stopFetch, stopWork
	r.done = make(chan struct{})
	go func() {
		defer close(r.done)
		worker.Run(fetch, work)
	}()
	return nil
}

func (r *ingestRuntime) close() error {
	var result error
	var published <-chan struct{}
	deadline, cancel := context.WithTimeout(context.Background(), r.shutdownTimeout)
	defer cancel()
	if r.publisher != nil {
		published = r.publisher.stop()
		select {
		case <-published:
		case <-deadline.Done():
			result = deadline.Err()
		}
	}
	if r.memory != nil {
		r.memory.Close()
	}
	if r.done != nil {
		if r.reader != nil {
			r.stopFetch()
		}
		select {
		case <-r.done:
		case <-deadline.Done():
			result = deadline.Err()
		}
		r.stopWork()
	}
	closed := make(chan error, 1)
	go func() {
		if r.done != nil {
			<-r.done
		}
		var err error
		if r.reader != nil {
			err = r.reader.Close()
		}
		if published != nil {
			<-published
			err = errors.Join(err, r.publisher.writer.Close())
		}
		if r.doris != nil {
			err = errors.Join(err, r.doris.Close())
		}
		closed <- err
	}()
	select {
	case err := <-closed:
		return errors.Join(result, err)
	case <-deadline.Done():
		return deadline.Err()
	}
}
