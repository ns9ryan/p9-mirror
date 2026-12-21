package svc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/segmentio/kafka-go"
)

func ensureIngestTopic(ctx context.Context, client *kafka.Client, name string) error {
	const pollInterval = 200 * time.Millisecond
	transport := &kafka.Transport{MetadataTTL: pollInterval}
	defer transport.CloseIdleConnections()
	startupClient := *client
	startupClient.Transport = transport

	request := &kafka.MetadataRequest{Topics: []string{name}}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	creationAccepted := false
	for {
		metadata, err := startupClient.Metadata(ctx, request)
		if err != nil {
			return fmt.Errorf("read Kafka metadata for ingest topic %q: %w", name, err)
		}
		if len(metadata.Topics) != 1 || metadata.Topics[0].Name != name {
			return fmt.Errorf("Kafka metadata did not include ingest topic %q", name)
		}

		topic := metadata.Topics[0]
		switch {
		case topic.Error == nil:
			if ingestPartitionsReady(topic.Partitions) {
				return nil
			}
		case errors.Is(topic.Error, kafka.UnknownTopicOrPartition):
			if !creationAccepted {
				response, err := startupClient.CreateTopics(ctx, &kafka.CreateTopicsRequest{
					Topics: []kafka.TopicConfig{{
						Topic: name, NumPartitions: -1, ReplicationFactor: -1,
					}},
				})
				if err != nil {
					return fmt.Errorf("create Kafka ingest topic %q: %w", name, err)
				}
				createErr, ok := response.Errors[name]
				if !ok {
					return fmt.Errorf("Kafka did not return a creation result for ingest topic %q", name)
				}
				switch {
				case createErr == nil, errors.Is(createErr, kafka.TopicAlreadyExists):
					creationAccepted = true
				case errors.Is(createErr, kafka.NotController):
					// Retry after Kafka refreshes the controller metadata.
				default:
					return fmt.Errorf("create Kafka ingest topic %q: %w", name, createErr)
				}
			}
		case errors.Is(topic.Error, kafka.LeaderNotAvailable):
			// Kafka may still be assigning leaders for a newly created topic.
		default:
			return fmt.Errorf("Kafka ingest topic %q: %w", name, topic.Error)
		}

		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for Kafka ingest topic %q to become ready: %w", name, ctx.Err())
		case <-ticker.C:
		}
	}
}

func ingestPartitionsReady(partitions []kafka.Partition) bool {
	for _, partition := range partitions {
		if partition.Error != nil || partition.Leader.Host == "" || partition.Leader.Port <= 0 {
			return false
		}
	}
	return len(partitions) > 0
}
