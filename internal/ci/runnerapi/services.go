package runnerapi

type ServiceSpec struct {
	// Name is the host name Steps reach the service at.
	Name        string              `json:"name"`
	Image       string              `json:"image"`
	Env         map[string]string   `json:"env,omitempty"`
	Credentials *ServiceCredentials `json:"credentials,omitempty"`
	Health      *ServiceHealth      `json:"health,omitempty"`
}

type ServiceCredentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// ServiceHealth overrides the image's own health check; an empty field keeps Docker's default. Durations are Docker's,
// such as "10s".
type ServiceHealth struct {
	Cmd         string `json:"cmd,omitempty"`
	Interval    string `json:"interval,omitempty"`
	Timeout     string `json:"timeout,omitempty"`
	StartPeriod string `json:"start_period,omitempty"`
	Retries     int    `json:"retries,omitempty"`
}
