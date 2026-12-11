package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

const unsubscribeKeyPurpose = "cloudzilla notification unsubscribe v1"

var ErrBadUnsubscribeToken = errors.New("this unsubscribe link isn't valid")

// UnsubscribeTarget is what an email's unsubscribe link turns off: one thread when Kind is set, else all of the
// user's notification email.
type UnsubscribeTarget struct {
	UserID int64
	RepoID int64
	Kind   string
	Number int64
}

// unsubscribeKeys signs unsubscribe links. They never expire: a mail client may offer the link months later, and the
// most a leaked one can do is mute one thread or turn off one user's email.
type unsubscribeKeys struct{ key []byte }

func newUnsubscribeKeys(secret string) unsubscribeKeys {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unsubscribeKeyPurpose))
	return unsubscribeKeys{key: mac.Sum(nil)}
}

func (k unsubscribeKeys) sign(payload string) []byte {
	mac := hmac.New(sha256.New, k.key)
	mac.Write([]byte(payload))
	return mac.Sum(nil)[:16]
}

func (k unsubscribeKeys) token(t UnsubscribeTarget) string {
	payload := fmt.Sprintf("%d.%d.%s.%d", t.UserID, t.RepoID, t.Kind, t.Number)
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(payload)) + "." + enc.EncodeToString(k.sign(payload))
}

func (k unsubscribeKeys) parse(token string) (UnsubscribeTarget, error) {
	enc := base64.RawURLEncoding
	p, s, ok := strings.Cut(token, ".")
	if !ok || len(k.key) == 0 {
		return UnsubscribeTarget{}, ErrBadUnsubscribeToken
	}
	payload, err1 := enc.DecodeString(p)
	sig, err2 := enc.DecodeString(s)
	if err1 != nil || err2 != nil || !hmac.Equal(sig, k.sign(string(payload))) {
		return UnsubscribeTarget{}, ErrBadUnsubscribeToken
	}
	f := strings.Split(string(payload), ".")
	if len(f) != 4 {
		return UnsubscribeTarget{}, ErrBadUnsubscribeToken
	}
	var t UnsubscribeTarget
	var errs [3]error
	t.UserID, errs[0] = strconv.ParseInt(f[0], 10, 64)
	t.RepoID, errs[1] = strconv.ParseInt(f[1], 10, 64)
	t.Kind = f[2]
	t.Number, errs[2] = strconv.ParseInt(f[3], 10, 64)
	if errors.Join(errs[:]...) != nil || (t.Kind != "" && checkThreadKind(t.Kind) != nil) {
		return UnsubscribeTarget{}, ErrBadUnsubscribeToken
	}
	return t, nil
}

// WithUnsubscribeLinks lets ParseUnsubscribe and Unsubscribe check the links EmailService.WithLinks signs with the
// same secret.
func (s *NotificationService) WithUnsubscribeLinks(secret string) *NotificationService {
	s.unsub = newUnsubscribeKeys(secret)
	return s
}

// UnsubscribeView describes an unsubscribe link for its confirmation page.
type UnsubscribeView struct {
	UnsubscribeTarget
	// Thread is "owner/repo#N", or empty when the link turns off all email.
	Thread string
}

// ParseUnsubscribe checks token and names what it turns off.
func (s *NotificationService) ParseUnsubscribe(ctx context.Context, token string) (UnsubscribeView, error) {
	t, err := s.unsub.parse(token)
	if err != nil {
		return UnsubscribeView{}, err
	}
	v := UnsubscribeView{UnsubscribeTarget: t}
	if t.Kind != "" {
		repo, err := s.repos.GetByID(ctx, t.RepoID)
		if err != nil {
			return UnsubscribeView{}, ErrBadUnsubscribeToken
		}
		v.Thread = fmt.Sprintf("%s/%s#%d", repo.OwnerName, repo.Name, t.Number)
	}
	return v, nil
}

// Unsubscribe applies token: it mutes the thread, or turns off the user's notification email.
func (s *NotificationService) Unsubscribe(ctx context.Context, token string) (UnsubscribeView, error) {
	v, err := s.ParseUnsubscribe(ctx, token)
	if err != nil {
		return v, err
	}
	if v.Kind != "" {
		if s.threads == nil {
			return v, errors.New("unsubscribe: thread subscriptions not configured")
		}
		return v, s.threads.Set(ctx, v.UserID, v.RepoID, v.Kind, v.Number, model.ThreadStateMuted)
	}
	u, err := s.userSvc.GetByID(ctx, v.UserID)
	if err != nil {
		return v, ErrBadUnsubscribeToken
	}
	return v, s.userSvc.UpdateNotificationPrefs(ctx, u.ID, model.NotificationPrefs{
		EmailDigest:       u.EmailDigest,
		NotifyPRReview:    u.NotifyPRReview,
		NotifyMention:     u.NotifyMention,
		NotifyRunFailures: u.NotifyRunFailures,
	})
}
