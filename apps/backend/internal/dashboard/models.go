package dashboard

import "time"

type Filter struct {
	From       time.Time
	To         time.Time
	Country    string
	Department string
}

type Organisation struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Country           string   `json:"country,omitempty"`
	JurisdictionCodes []string `json:"jurisdiction_codes"`
	Branches          int64    `json:"branches"`
	Departments       int64    `json:"departments"`
	Employees         int64    `json:"employees"`
}

type Metric struct {
	Key         string   `json:"key"`
	Label       string   `json:"label"`
	Value       int64    `json:"value"`
	Methodology string   `json:"methodology"`
	Drilldown   string   `json:"drilldown,omitempty"`
	FilterNotes []string `json:"filter_notes,omitempty"`
}

type Breakdown struct {
	Dimension string `json:"dimension"`
	Category  string `json:"category"`
	Metric    string `json:"metric"`
	Value     int64  `json:"value"`
}

type Trend struct {
	Month  string `json:"month"`
	Metric string `json:"metric"`
	Value  int64  `json:"value"`
}

type Snapshot struct {
	GeneratedAt  time.Time    `json:"generated_at"`
	From         string       `json:"from"`
	To           string       `json:"to"`
	Country      string       `json:"country,omitempty"`
	Department   string       `json:"department,omitempty"`
	Organisation Organisation `json:"organisation"`
	Metrics      []Metric     `json:"metrics"`
	Breakdowns   []Breakdown  `json:"breakdowns"`
	Trends       []Trend      `json:"trends"`
	Methodology  []string     `json:"methodology"`
}
