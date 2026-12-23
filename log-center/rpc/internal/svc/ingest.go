// 本文件负责摄取组件的启动、协调和资源关闭。
package svc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/segmentio/kafka-go"
	"oa.98ent.com/p9/log-center/internal/catalog"
	"oa.98ent.com/p9/log-center/internal/ingest"
	"oa.98ent.com/p9/log-center/rpc/internal/report"
)

type ingestRuntime struct {
	doris           *ingest.Doris
	memory          *ingest.MemoryQueue
	reader          *kafka.Reader
	writeTransport  *kafka.Transport
	publisher       *kafkaPublisher
	stopFetch       context.CancelFunc
	stopWork        context.CancelFunc
	done            chan struct{}
	shutdownTimeout time.Duration
}

// openIngest 初始化上报入口、消费者和 Doris 补写 worker。
func (s *ServiceContext) openIngest() error {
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
	dorisOptions, err := c.Doris.ClientOptions()
	if err != nil {
		return err
	}
	r.doris, err = ingest.NewDorisWithConfig(dorisOptions, c.Doris.PoolSettings())
	if err != nil {
		return err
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
		auth, err := k.Auth.SASLMechanism()
		if err != nil {
			return err
		}
		kafkaClient := &kafka.Client{Addr: kafka.TCP(k.Brokers...), Timeout: c.OperationTimeout}
		if err := ensureIngestTopic(startup, kafkaClient, k.Topic, auth); err != nil {
			return err
		}
		writer := report.NewKafkaWriter(k.Brokers, k.Topic)
		readerConfig := kafka.ReaderConfig{
			Brokers: k.Brokers, Topic: k.Topic, GroupID: k.GroupID,
			StartOffset: kafka.FirstOffset, CommitInterval: 0, QueueCapacity: c.BatchSize, MaxWait: c.FlushInterval,
		}
		// 匿名模式沿用驱动默认值。认证模式使用独立连接，不修改全局默认拨号器。
		if auth != nil {
			r.writeTransport = &kafka.Transport{SASL: auth}
			writer.Transport = r.writeTransport
			dialer := *kafka.DefaultDialer
			dialer.SASLMechanism = auth
			readerConfig.Dialer = &dialer
		}
		r.publisher = &kafkaPublisher{writer: writer, slots: make(chan struct{}, k.PublishConcurrency)}
		r.reader = kafka.NewReader(readerConfig)
		publisher, reader, timeout = r.publisher, r.reader, k.PublishTimeout
	} else {
		r.memory = ingest.NewMemoryQueue(c.Memory.QueueCapacity)
		publisher, reader = r.memory, r.memory
	}
	// 同一站点的副本共用签名密钥，保证跨实例重试可以验证原预分配凭证。
	s.reporting, err = report.New(s.Events, publisher, s.Config.SigningKey, timeout)
	if err != nil {
		return err
	}
	cachedDirectory := catalog.NewCache(directory, c.CatalogTTL)
	settings := ingest.Settings{
		BatchSize: c.BatchSize, BatchWait: c.FlushInterval, RetryDelay: c.RetryDelay,
		OperationTimeout: c.OperationTimeout, Enrichment: enrichment,
	}
	consumer := ingest.NewConsumer(reader, kafkaMode, s.mongo, cachedDirectory, settings, c.MaxRetryDelay)
	backfill := ingest.NewDorisBackfill(s.mongo, r.doris, settings, c.MaxRetryDelay)
	work, stopWork := context.WithCancel(context.Background())
	fetch, stopFetch := context.WithCancel(work)
	r.stopFetch, r.stopWork = stopFetch, stopWork
	r.done = make(chan struct{})
	go func() {
		defer close(r.done)
		// 先让摄取处理完已接管的批次，再取消补写并等待它退出。
		backfillCtx, stopBackfill := context.WithCancel(work)
		backfillDone := make(chan struct{})
		go func() {
			defer close(backfillDone)
			backfill.Run(backfillCtx)
		}()
		defer func() {
			stopBackfill()
			<-backfillDone
		}()
		consumer.Run(fetch, work)
	}()
	return nil
}

// close 停止上报和拉取，等待 worker 退出后关闭资源。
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
		if r.writeTransport != nil {
			r.writeTransport.CloseIdleConnections()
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
