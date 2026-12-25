package model

// CIActionSource is a stored copy of an outside repository at one commit. Host and Path are in lower case.
type CIActionSource struct {
	ID         int64
	Host       string
	Path       string
	SHA        string
	Size       int64
	StorageKey string
}
