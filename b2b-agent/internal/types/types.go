package types

// AdSet represents a minified version of Facebook's Adset data.
type AdSet struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Spend     float64 `json:"spend"`
	CPA       float64 `json:"cpa"`
	Clicks    int     `json:"clicks"`
	Leads     int     `json:"leads"`
	Objective string  `json:"objective"`
}

// LLMResponse specifies the expected structured output from the LLM prompt.
type LLMResponse struct {
	Action string `json:"action"` // "kill", "scale", "skip"
	ID     string `json:"id"`
	Reason string `json:"reason"`
}
