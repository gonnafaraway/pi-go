package agent

// Add accumulates a completed request without retaining provider-owned pointers.
func (u *Usage) Add(v *Usage) {
	if v == nil {
		return
	}
	first := *u == (Usage{})
	u.Input += v.Input
	u.Output += v.Output
	u.TotalTokens += v.TotalTokens
	u.CacheRead += v.CacheRead
	u.CacheWrite += v.CacheWrite
	u.CacheWrite1h += v.CacheWrite1h
	u.Reasoning += v.Reasoning
	if v.ImageOutput != nil {
		if u.ImageOutput == nil {
			u.ImageOutput = new(int)
		}
		*u.ImageOutput += *v.ImageOutput
	}
	if v.Cost == nil {
		if u.Cost != nil {
			u.Cost.TotalFromProvider = false
		}
		return
	}
	if u.Cost == nil {
		u.Cost = &Cost{TotalFromProvider: first}
	}
	u.Cost.Input += v.Cost.Input
	u.Cost.Output += v.Cost.Output
	u.Cost.CacheRead += v.Cost.CacheRead
	u.Cost.CacheWrite += v.Cost.CacheWrite
	u.Cost.Total += v.Cost.Total
	u.Cost.TotalFromProvider = u.Cost.TotalFromProvider && v.Cost.TotalFromProvider
}
