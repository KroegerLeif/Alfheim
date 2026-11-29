package kiosk

// MembersSection is the members part of the summary.
type MembersSection struct {
	Status Status   `json:"status" enum:"ok,unavailable,disabled,not_installed"`
	Items  []Member `json:"items"`
}

// ChoresSection is today's chores; Today is null unless Status is ok.
type ChoresSection struct {
	Status Status       `json:"status" enum:"ok,unavailable,disabled,not_installed"`
	Today  *ChoresToday `json:"today"`
}

// HomeSection is the Home Assistant part; Home is null unless Status is ok.
type HomeSection struct {
	Status Status `json:"status" enum:"ok,unavailable,disabled,not_installed"`
	Home   *Home  `json:"home"`
}

// MediaSection lists what plays right now.
type MediaSection struct {
	Status Status    `json:"status" enum:"ok,unavailable,disabled,not_installed"`
	Items  []Playing `json:"items"`
}

// HealthSection is app health; Health is null unless Status is ok.
type HealthSection struct {
	Status Status  `json:"status" enum:"ok,unavailable,disabled,not_installed"`
	Health *Health `json:"health"`
}

// Summary is the body of GET /api/v1/kiosk/summary. It carries no timestamp
// of its own, so an unchanged home yields the same ETag and a 304.
type Summary struct {
	Members MembersSection `json:"members"`
	Chores  ChoresSection  `json:"chores"`
	Home    HomeSection    `json:"home"`
	Media   MediaSection   `json:"media"`
	Health  HealthSection  `json:"health"`
}
