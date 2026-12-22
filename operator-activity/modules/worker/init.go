package worker

import (
	"log"
	"sync"

	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/internal/svc"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
	"oa.98ent.com/p9/operator-activity/modules/worker/order"
	"oa.98ent.com/p9/operator-activity/modules/worker/schedule"

	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/proc"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
)

type WorkerManager struct {
	temporalClient client.Client
	entClient      *ent.Client
	publisher      *repository.KafkaPublisher
}

func NewWorkerManager(ctx *svc.ServiceContext) *WorkerManager {
	tc, err := client.Dial(client.Options{
		HostPort:  ctx.Config.TemporalInfo.Address,
		Namespace: ctx.Config.TemporalInfo.Namespace,
	})
	if err != nil {
		logx.Must(err)
	}

	return &WorkerManager{
		temporalClient: tc,
		entClient:      ctx.DB,
		publisher:      ctx.Publisher,
	}
}

// Start 启动工作流worker
func (wm *WorkerManager) Start() {
	defer wm.temporalClient.Close()

	registrars := wm.getAllWorkerRegistrars()
	workers := wm.registerAllWorkers(wm.temporalClient, registrars)
	wm.startWorkers(workers)
}

func (wm *WorkerManager) getAllWorkerRegistrars() []WorkerRegistrar {
	return []WorkerRegistrar{
		order.NewRegistrar(wm.temporalClient, wm.entClient, wm.publisher),
		schedule.NewRegistrar(wm.temporalClient, wm.entClient, wm.publisher),
	}
}

func (wm *WorkerManager) registerAllWorkers(c client.Client, registrars []WorkerRegistrar) []worker.Worker {
	var workers []worker.Worker
	for _, registrar := range registrars {
		w := registrar.Register()
		log.Printf("registered worker: %s\n", registrar.Name())
		workers = append(workers, w)
	}
	return workers
}

func (wm *WorkerManager) startWorkers(workers []worker.Worker) {
	interruptCh := make(chan any)
	go func() {
		<-proc.Done()
		close(interruptCh)
	}()

	var wg sync.WaitGroup
	wg.Add(len(workers))
	for i := range workers {
		w := workers[i]
		go func() {
			defer wg.Done()
			if err := w.Run(interruptCh); err != nil {
				log.Printf("Unable to start worker: %v", err)
			}
		}()
	}
	wg.Wait()
}

type WorkerRegistrar interface {
	Register() worker.Worker
	Name() string
}
