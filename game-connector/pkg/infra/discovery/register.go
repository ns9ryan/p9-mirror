package discovery

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	clientv3 "go.etcd.io/etcd/client/v3"
	"go.etcd.io/etcd/client/v3/naming/endpoints"
)

// Registration keeps one service instance registered in etcd as <namespace>/<service>/<addr>, with the
// value format of the etcd naming package. It is the counterpart of Dial: services registered here are
// found by every platform service's resolver, and the other way round.
//
// It renews its lease, re-registers when the lease or the key is lost, and removes the key on Stop.
type Registration struct {
	cli     *clientv3.Client
	manager endpoints.Manager
	key     string
	addr    string
	ttl     int64

	ctx     context.Context
	cancel  context.CancelFunc
	leaseID clientv3.LeaseID
	ready   chan struct{}
	once    sync.Once
	stopped chan struct{}
}

const defaultTTL = 10 // seconds

// Register starts registering addr (host:port, as callers should dial it) under service.
// ttl <= 0 uses 10 seconds. It returns at once; use Ready to wait for the first success.
func Register(etcd clientv3.Config, namespace, service, addr string, ttl int64) (*Registration, error) {
	if namespace == "" {
		namespace = DefaultNamespace
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	cli, err := clientv3.New(etcd)
	if err != nil {
		return nil, fmt.Errorf("discovery: etcd client: %w", err)
	}
	em, err := endpoints.NewManager(cli, fmt.Sprintf("%s/%s", namespace, service))
	if err != nil {
		cli.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &Registration{
		cli: cli, manager: em, key: fmt.Sprintf("%s/%s/%s", namespace, service, addr), addr: addr, ttl: ttl,
		ctx: ctx, cancel: cancel, ready: make(chan struct{}), stopped: make(chan struct{}),
	}
	go r.loop()
	return r, nil
}

// Key is the etcd key this registration owns.
func (r *Registration) Key() string { return r.key }

// Ready waits for the first successful registration.
func (r *Registration) Ready(timeout time.Duration) error {
	select {
	case <-r.ready:
		return nil
	case <-time.After(timeout):
		return fmt.Errorf("service register timeout: %s", r.key)
	}
}

// Stop removes the registration and waits for the loop to finish.
func (r *Registration) Stop() {
	if r == nil {
		return
	}
	r.cancel()
	<-r.stopped
	r.cli.Close()
}

func (r *Registration) loop() {
	defer close(r.stopped)
	backoff := time.Second
	for {
		select {
		case <-r.ctx.Done():
			r.cleanup()
			return
		default:
		}
		if err := r.registerOnce(); err != nil {
			logx.Errorf("discovery register failed key=%s: %v", r.key, err)
			backoff = nextBackoff(backoff)
			r.sleep(backoff)
			continue
		}
		logx.Infof("discovery register ok key=%s", r.key)
		r.once.Do(func() { close(r.ready) })
		backoff = time.Second
		if err := r.keepAlive(); err != nil {
			logx.Errorf("discovery keepalive broken key=%s: %v", r.key, err)
			r.leaseID = 0 // do not retry with the dead lease
			backoff = nextBackoff(backoff)
			r.sleep(backoff)
		}
	}
}

func (r *Registration) sleep(d time.Duration) {
	select {
	case <-time.After(d):
	case <-r.ctx.Done():
	}
}

func (r *Registration) registerOnce() error {
	if r.leaseID != 0 { // drop a stale lease first so it cannot linger
		_, _ = r.cli.Revoke(context.Background(), r.leaseID)
		r.leaseID = 0
	}
	ctx, cancel := context.WithTimeout(r.ctx, 5*time.Second)
	defer cancel()
	lease, err := r.cli.Grant(ctx, r.ttl)
	if err != nil {
		return err
	}
	r.leaseID = lease.ID
	return r.manager.AddEndpoint(ctx, r.key, endpoints.Endpoint{Addr: r.addr}, clientv3.WithLease(r.leaseID))
}

// keepAlive renews the lease until it breaks or the key disappears from etcd.
func (r *Registration) keepAlive() error {
	ch, err := r.cli.KeepAlive(r.ctx, r.leaseID)
	if err != nil {
		return err
	}
	// KeepAlive alone may not notice a lease that expired on the server, so also check the key.
	every := time.Duration(r.ttl) * time.Second / 3
	if every < time.Second {
		every = time.Second
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return nil
		case <-tick.C:
			if !r.exists() {
				return errors.New("endpoint missing from etcd")
			}
		case resp, ok := <-ch:
			if !ok || resp == nil {
				return errors.New("keepalive ended")
			}
		}
	}
}

func (r *Registration) exists() bool {
	ctx, cancel := context.WithTimeout(r.ctx, 2*time.Second)
	defer cancel()
	resp, err := r.cli.Get(ctx, r.key)
	return err == nil && len(resp.Kvs) > 0
}

func (r *Registration) cleanup() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.manager.DeleteEndpoint(ctx, r.key)
	if r.leaseID != 0 {
		_, _ = r.cli.Revoke(ctx, r.leaseID)
		r.leaseID = 0
	}
	logx.Infof("discovery register cleaned up key=%s", r.key)
}

func nextBackoff(cur time.Duration) time.Duration {
	next := cur * 2
	if next > 30*time.Second {
		next = 30 * time.Second
	}
	return next/2 + time.Duration(rand.Int63n(int64(next/2)))
}
