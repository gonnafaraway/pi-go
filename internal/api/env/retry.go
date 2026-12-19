package env

type RetrySettings struct {
	Enabled                                  *bool
	MaxRetries, BaseDelayMS, MaxAgentDelayMS int
	Provider                                 struct{ MaxRetries, MaxRetryDelayMS, TimeoutMS int }
}

func defaultRetry() RetrySettings {
	cfg := RetrySettings{MaxRetries: 3, BaseDelayMS: 2000, MaxAgentDelayMS: 60000}
	cfg.Provider.MaxRetryDelayMS = 60000
	cfg.Provider.TimeoutMS = 300000
	return cfg
}

func (r RetrySettings) valid() bool {
	if r.MaxRetries < 0 || r.Provider.MaxRetries < 0 {
		return false
	}
	for _, ms := range []int{r.BaseDelayMS, r.MaxAgentDelayMS, r.Provider.MaxRetryDelayMS, r.Provider.TimeoutMS} {
		if ms < 0 || int64(ms) > 9223372036854 {
			return false
		}
	}
	return true
}
