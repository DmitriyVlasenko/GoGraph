package main

import (
	"context"
	"net/http"

	"github.com/hibiken/asynq"
	"github.com/robfig/cron/v3"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"
)

func jobs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	temporal, err := client.Dial(client.Options{})
	if err == nil {
		_, _ = temporal.ExecuteWorkflow(ctx, client.StartWorkflowOptions{}, processCatalog)
		worker.New(temporal, "fixture-private-queue", worker.Options{}).RegisterWorkflow(processCatalog)
	}
	redis := asynq.RedisClientOpt{Addr: "localhost:6379"}
	queue := asynq.NewClient(redis)
	_, _ = queue.EnqueueContext(ctx, asynq.NewTask("fixture-private-task", nil))
	asynq.NewServeMux().HandleFunc("fixture-private-task", consume)
	schedule := cron.New()
	_, _ = schedule.AddFunc("@daily", refreshCatalog)
	schedule.Start()
	w.WriteHeader(http.StatusNoContent)
}

func processCatalog(ctx workflow.Context) error {
	return workflow.ExecuteActivity(ctx, func() error { return nil }).Get(ctx, nil)
}

func consume(context.Context, *asynq.Task) error { return nil }

func refreshCatalog() {}
