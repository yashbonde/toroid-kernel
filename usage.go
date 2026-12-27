package toroid

// Usage is the token + dollar accounting for one llm-step (or a rollup of
// them). A priced step records whether its cost was reported by the gateway
// or estimated from token usage at the gateway catalog rates.
type Usage struct {
	Output     int64
	Input      int64
	Reasoning  int64
	CacheRead  int64
	CacheWrite int64
	Cost       float64
	PricingOK  bool
	CostSource string `json:"cost_source,omitempty"`
}

// TotalTokens is the count of tokens the step consumed: input, output, and
// reasoning. Cache reads and writes are reported separately on the struct
// because they are priced at their own rates.
func (u Usage) TotalTokens() int64 {
	return u.Input + u.Output + u.Reasoning
}
