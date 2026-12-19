package chat

import (
	"context"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type retryModel interface {
	RetryDelay(error, int) (time.Duration, int, bool)
	WaitRetry(context.Context, time.Duration) error
}

func (c *Chat) retry(
	ctx context.Context,
	emit func(agent.Event),
	request func() (agent.Message, error),
) (agent.Message, error) {
	m, err := request()
	policy, ok := c.model.(retryModel)
	if !ok {
		return m, err
	}
	attempts := 0
	for err != nil && ctx.Err() == nil && !IsContextOverflow(err) {
		delay, limit, again := policy.RetryDelay(err, attempts+1)
		if !again {
			break
		}
		attempts++
		emit(
			agent.Event{
				Type:         "auto_retry_start",
				Attempt:      attempts,
				MaxAttempts:  limit,
				DelayMS:      delay.Milliseconds(),
				ErrorMessage: err.Error(),
			},
		)
		if waitErr := policy.WaitRetry(ctx, delay); waitErr != nil {
			err = waitErr
			break
		}
		if ctx.Err() != nil {
			err = ctx.Err()
			break
		}
		m, err = request()
	}
	if attempts > 0 {
		end := agent.Event{Type: "auto_retry_end", Attempt: attempts, Success: new(err == nil)}
		if err != nil {
			end.FinalError = err.Error()
		}
		emit(end)
	}
	return m, err
}
