package service

import (
	"errors"
	"log/slog"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/secretbox"
)

const importTokenPurpose = "import-token"

const redactedToken = "[redacted]"

// importToken prints as a placeholder, so no log line or error can carry it by accident. It holds a pointer because fmt
// skips the methods below for an unexported field of another struct, and prints a nested pointer as an address.
type importToken struct{ secret *string }

func newImportToken(s string) importToken {
	if s == "" {
		return importToken{}
	}
	return importToken{&s}
}

func (t importToken) empty() bool { return t.secret == nil }

func (t importToken) reveal() string {
	if t.secret == nil {
		return ""
	}
	return *t.secret
}

func (importToken) String() string               { return redactedToken }
func (importToken) GoString() string             { return redactedToken }
func (importToken) LogValue() slog.Value         { return slog.StringValue(redactedToken) }
func (importToken) MarshalText() ([]byte, error) { return []byte(redactedToken), nil }

func sealImportToken(box *secretbox.Box, token importToken) ([]byte, error) {
	if token.empty() {
		return nil, nil
	}
	sealed, err := box.Seal(importTokenPurpose, []byte(token.reveal()))
	if errors.Is(err, secretbox.ErrNoKey) {
		return nil, nil
	}
	return sealed, err
}

var errImportTokenGone = errors.New("the import's token is gone")

func openImportToken(box *secretbox.Box, job model.Import) (importToken, error) {
	if !job.HasToken {
		return importToken{}, nil
	}
	if len(job.TokenEnc) == 0 {
		return importToken{}, errImportTokenGone
	}
	plain, err := box.Open(importTokenPurpose, job.TokenEnc)
	if err != nil {
		return importToken{}, err
	}
	return newImportToken(string(plain)), nil
}
