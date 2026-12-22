package view

import "sync/atomic"

var buildVersion atomic.Pointer[string]

func SetVersion(v string) { buildVersion.Store(&v) }

func Version() string {
	if v := buildVersion.Load(); v != nil {
		return *v
	}
	return "dev"
}
