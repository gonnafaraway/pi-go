// Package workqueue runs bounded, durable pull jobs over a caller-owned NATS connection.
package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/gonnafaraway/pi-go/internal/domain/work"
)

type Queue struct {
	js       jetstream.JetStream
	stream   jetstream.Stream
	consumer jetstream.Consumer
	prefix   string
}

type Result struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Failed bool   `json:"failed"`
}

// Open never modifies an existing stream's retention policy.
func Open(ctx context.Context, conn *nats.Conn, name string) (*Queue, error) {
	if conn == nil || !work.ValidID(name) {
		return nil, errors.New("expected NATS connection and queue name")
	}
	js, err := jetstream.New(conn)
	if err != nil {
		return nil, err
	}
	prefix := "PI_" + name
	subject := prefix + ".jobs"
	stream, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: prefix, Subjects: []string{subject, prefix + ".results.*"}, Storage: jetstream.FileStorage,
		MaxAge: 24 * time.Hour, MaxBytes: 256 << 20, Discard: jetstream.DiscardNew, Duplicates: 10 * time.Minute,
	})
	if err != nil {
		return nil, err
	}
	consumer, err := stream.CreateConsumer(
		ctx,
		jetstream.ConsumerConfig{
			Durable:       "workers",
			FilterSubject: subject,
			AckPolicy:     jetstream.AckExplicitPolicy,
			AckWait:       time.Minute,
			MaxAckPending: 64,
		},
	)
	if err != nil {
		return nil, err
	}
	return &Queue{js: js, stream: stream, consumer: consumer, prefix: prefix}, nil
}

func (q *Queue) Submit(ctx context.Context, job work.Job) error {
	if err := job.Validate(); err != nil {
		return err
	}
	data, err := json.Marshal(job)
	if err != nil {
		return err
	}
	_, err = q.js.Publish(ctx, q.prefix+".jobs", data, jetstream.WithMsgID("job-"+job.ID))
	return err
}

func (q *Queue) Result(ctx context.Context, id string) (Result, error) {
	if !work.ValidID(id) {
		return Result{}, errors.New("invalid job ID")
	}
	msg, err := q.stream.GetLastMsgForSubject(ctx, q.prefix+".results."+id)
	if err != nil {
		return Result{}, err
	}
	var result Result
	if err = json.Unmarshal(msg.Data, &result); err != nil {
		return Result{}, err
	}
	if result.ID != id {
		return Result{}, errors.New("unexpected result ID")
	}
	return result, nil
}

// HandleOne acknowledges only after publishing the result. A crash between
// running and publishing is at-least-once, so the executor must be idempotent.
func (q *Queue) HandleOne(ctx context.Context, run work.Execute) error {
	if run == nil {
		return errors.New("missing executor")
	}
	msg, err := q.consumer.Next(jetstream.FetchContext(ctx))
	if err != nil {
		return err
	}
	var job work.Job
	if json.Unmarshal(msg.Data(), &job) != nil || job.Validate() != nil {
		return errors.Join(errors.New("invalid job"), msg.Term())
	}
	if _, err = q.Result(ctx, job.ID); err == nil {
		return msg.DoubleAck(ctx)
	} else if !errors.Is(err, jetstream.ErrMsgNotFound) {
		return err
	}
	meta, err := msg.Metadata()
	if err != nil {
		return err
	}
	text, runErr := execute(ctx, msg, job, run)
	if ctx.Err() != nil {
		return errors.Join(ctx.Err(), msg.Nak())
	}
	if runErr != nil && meta.NumDelivered < 5 {
		return errors.Join(runErr, msg.NakWithDelay(time.Second))
	}
	if runErr != nil {
		text = ""
	}
	data, err := json.Marshal(Result{ID: job.ID, Text: text, Failed: runErr != nil})
	if err != nil {
		return err
	}
	_, err = q.js.Publish(ctx, q.prefix+".results."+job.ID, data, jetstream.WithMsgID("result-"+job.ID))
	if err != nil {
		return fmt.Errorf("publish job result: %w", err)
	}
	return errors.Join(runErr, msg.DoubleAck(ctx))
}

func execute(ctx context.Context, msg jetstream.Msg, job work.Job, run work.Execute) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if msg.InProgress() != nil {
					cancel()
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-done }()
	value, err := run(ctx, job)
	return value, errors.Join(err, ctx.Err())
}
