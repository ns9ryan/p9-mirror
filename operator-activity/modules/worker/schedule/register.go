package schedule

import (
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"oa.98ent.com/p9/operator-activity/ent"
	"oa.98ent.com/p9/operator-activity/modules/activity/repository"
)

// Registrar 定时任务 worker 注册器
type Registrar struct {
	temporalClient client.Client
	entClient      *ent.Client
	publisher      *repository.KafkaPublisher
}

// NewRegistrar 创建定时任务 worker 注册器
func NewRegistrar(tc client.Client, ec *ent.Client, publisher *repository.KafkaPublisher) *Registrar {
	return &Registrar{
		temporalClient: tc,
		entClient:      ec,
		publisher:      publisher,
	}
}

// Register 注册定时任务 worker
func (r *Registrar) Register() worker.Worker {
	w := worker.New(r.temporalClient, ScheduleTaskQueue, worker.Options{})

	// 注册工作流
	w.RegisterWorkflow(ScheduledTaskWorkflow)

	// 注册活动
	a := &ScheduledTaskActivities{
		client: r.entClient,
	}
	w.RegisterActivity(a.ExecuteTask)

	return w
}

// Name 返回 worker 名称
func (r *Registrar) Name() string {
	return "schedule"
}
