package extensions

import (
	"context"
	"encoding/json"
	"time"

	"github.com/dop251/goja"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// One VM runs one hook at a time. Pause its execution budget while the user
// answers an interactive question. The parent context can still abort it.
func (r *runtime) dispatchEvent(ctx context.Context, raw []byte) (goja.Value, error) {
	host := agent.CurrentUI(ctx)
	remaining := 5 * time.Second
	start := time.Now()
	stop := r.interruptAfter(ctx, remaining)
	defer func() {
		stop()
		r.ui = nil
		r.waitForIO = nil
	}()
	r.waitForIO = func(call func(context.Context) (any, error)) (any, error) {
		stop()
		remaining -= time.Since(start)
		defer func() {
			start = time.Now()
			stop = r.interruptAfter(ctx, remaining)
			if remaining <= 0 {
				r.vm.Interrupt(context.DeadlineExceeded)
			}
		}()
		if remaining <= 0 {
			return nil, context.DeadlineExceeded
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return call(ctx)
	}
	if host != nil {
		r.ui = func(method string, fields object) any {
			switch method {
			case "input", "editor", "confirm", "select":
				result, _ := r.waitForIO(
					func(ctx context.Context) (any, error) { return host(ctx, method, fields), nil },
				)
				return result
			}
			return host(ctx, method, fields)
		}
	}
	return r.dispatch(goja.Undefined(), r.vm.ToValue(string(raw)))
}

func (r *runtime) uiCall(method, raw string) string {
	if r.ui == nil {
		return "null"
	}
	var fields object
	if json.Unmarshal([]byte(raw), &fields) != nil || fields == nil {
		return "null"
	}
	data, err := json.Marshal(r.ui(method, fields))
	if err != nil {
		return "null"
	}
	return string(data)
}
