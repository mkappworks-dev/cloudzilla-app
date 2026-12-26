package model

import "time"

const MaxPasskeysPerUser = 20

type Passkey struct {
	ID             int64
	UserID         int64
	CredentialID   []byte
	PublicKey      []byte
	SignCount      uint32
	AAGUID         []byte
	Transports     []string
	BackupEligible bool
	BackupState    bool
	RPID           string
	Name           string
	CreatedAt      time.Time
	LastUsedAt     *time.Time
}

type PasskeyPurpose string

const (
	PasskeyRegister      PasskeyPurpose = "register"
	PasskeySignIn        PasskeyPurpose = "sign_in"
	PasskeySecondFactor  PasskeyPurpose = "second_factor"
	PasskeyConfirm       PasskeyPurpose = "confirm"
	PasskeyPasswordReset PasskeyPurpose = "password_reset"
)

// UserID is 0 for a sign-in, whose user is not known yet; BrowserHash is set for a sign-in only.
type PasskeyChallenge struct {
	Hash        string
	Purpose     PasskeyPurpose
	UserID      int64
	BrowserHash string
	Session     []byte
}
