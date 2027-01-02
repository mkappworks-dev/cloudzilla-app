package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/concurrency"
	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/metrics"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
	"github.com/mkappworks-dev/cloudzilla-app/internal/store"
)

const (
	webhookTimeout     = 10 * time.Second
	webhookMaxAttempts = 5
)

// Refused at create time; the message is safe to show the user.
type WebhookURLError struct{ Reason string }

func (e *WebhookURLError) Error() string { return e.Reason }

type WebhookService struct {
	webhooks   *store.WebhookStore
	client     *http.Client
	allowLocal bool

	queueMu  sync.Mutex
	queues   map[int64][]queuedDelivery
	queueMax int
}

const (
	webhookQueueMax = 1000
	actionDeleted   = "deleted"
)

type queuedDelivery struct {
	hook    model.Webhook
	event   string
	payload []byte
	subject model.WebhookSubject
	at      time.Time
}

func NewWebhookService(webhooks *store.WebhookStore, cfg config.WebhookConfig) *WebhookService {
	return &WebhookService{
		webhooks:   webhooks,
		client:     newWebhookHTTPClient(cfg.AllowLocalNetworks),
		allowLocal: cfg.AllowLocalNetworks,
		queueMax:   webhookQueueMax,
	}
}

// Every address is vetted at dial time, which also covers DNS answers that change after the webhook was created.
func newWebhookHTTPClient(allowLocal bool) *http.Client {
	dialer := &net.Dialer{Timeout: webhookTimeout, KeepAlive: 30 * time.Second}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	// Through a proxy the dial check would vet the proxy, not the endpoint.
	tr.Proxy = nil
	if !allowLocal {
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialPublic(ctx, dialer, network, addr)
		}
	}
	return &http.Client{
		Transport: tr,
		Timeout:   webhookTimeout,
		// The 3xx is the endpoint's answer; following it would post to a URL nobody registered.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// Catches a bad URL early; dialPublic is what enforces the policy on every delivery.
func checkWebhookURL(ctx context.Context, rawURL string, allowLocal bool) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return &WebhookURLError{Reason: "Payload URL must be an http or https URL."}
	}
	if u.Hostname() == "" {
		return &WebhookURLError{Reason: "Payload URL must include a host."}
	}
	if allowLocal {
		return nil
	}
	// A host that doesn't resolve yet is left to the dial-time check.
	var blocked *PrivateNetworkError
	if _, err := resolvePublic(ctx, u.Hostname()); errors.As(err, &blocked) {
		return &WebhookURLError{Reason: blocked.Error() + ". An administrator can allow this with webhook.allow_local_networks."}
	}
	return nil
}

func (s *WebhookService) Create(ctx context.Context, repoID int64, url, secret, events string) (*model.Webhook, error) {
	return s.create(ctx, &model.Webhook{RepoID: repoID, URL: url, Secret: secret, Events: events})
}

func (s *WebhookService) CreateForOrg(ctx context.Context, orgID int64, url, secret, events string) (*model.Webhook, error) {
	return s.create(ctx, &model.Webhook{OrgID: orgID, URL: url, Secret: secret, Events: events})
}

func (s *WebhookService) create(ctx context.Context, wh *model.Webhook) (*model.Webhook, error) {
	if err := checkWebhookURL(ctx, wh.URL, s.allowLocal); err != nil {
		return nil, err
	}
	if wh.Events == "" {
		wh.Events = "push,issues,pull_request"
	}
	wh.Active = true
	if err := s.webhooks.Create(ctx, wh); err != nil {
		return nil, fmt.Errorf("webhook create: %w", err)
	}
	return wh, nil
}

func (s *WebhookService) ListByRepo(ctx context.Context, repoID int64) ([]model.Webhook, error) {
	return s.webhooks.ListByRepo(ctx, repoID)
}

func (s *WebhookService) ListByOrg(ctx context.Context, orgID int64) ([]model.Webhook, error) {
	return s.webhooks.ListByOrg(ctx, orgID)
}

func (s *WebhookService) CountByOrg(ctx context.Context, orgID int64) (int, error) {
	return s.webhooks.CountByOrg(ctx, orgID)
}

func (s *WebhookService) Delete(ctx context.Context, id, repoID int64) error {
	return s.webhooks.Delete(ctx, id, repoID)
}

func (s *WebhookService) DeleteForOrg(ctx context.Context, id, orgID int64) error {
	return s.webhooks.DeleteForOrg(ctx, id, orgID)
}

func (s *WebhookService) ListDeliveries(ctx context.Context, webhookID, repoID int64) ([]model.WebhookDelivery, error) {
	wh, err := s.webhooks.GetByID(ctx, webhookID)
	if err != nil {
		return nil, fmt.Errorf("webhook not found: %w", err)
	}
	if wh.RepoID != repoID {
		return nil, fmt.Errorf("forbidden")
	}
	return s.webhooks.ListDeliveriesWithRetry(ctx, webhookID)
}

func (s *WebhookService) ListDeliveriesForOrg(ctx context.Context, webhookID, orgID int64) ([]model.WebhookDelivery, error) {
	wh, err := s.webhooks.GetByID(ctx, webhookID)
	if err != nil {
		return nil, fmt.Errorf("webhook not found: %w", err)
	}
	if wh.OrgID != orgID {
		return nil, fmt.Errorf("forbidden")
	}
	return s.webhooks.ListDeliveriesWithRetry(ctx, webhookID)
}

func (s *WebhookService) Dispatch(repoID int64, event string, payload any) {
	if s == nil {
		return
	}
	ctx := context.Background()
	hooks, err := s.webhooks.ListForRepoEvents(ctx, repoID)
	if err != nil {
		return
	}
	hooks = slices.DeleteFunc(hooks, func(wh model.Webhook) bool {
		return !wh.Active || !strings.Contains(","+wh.Events+",", ","+event+",")
	})
	if len(hooks) == 0 {
		return
	}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}
	if err := s.refuseHiddenIssue(ctx, payloadBytes); err != nil {
		if !errors.Is(err, ErrHiddenDelivery) {
			slog.Error("webhook: can't tell whether an issue or pull request is hidden; not sent", "repo_id", repoID, "event", event, "error", err)
		}
		return
	}
	subject := webhookSubject(repoID, payload)
	for _, wh := range hooks {
		s.enqueue(ctx, wh, event, payloadBytes, subject)
	}
}

var ErrHiddenDelivery = errors.New("this delivery is about something private or deleted, and is not sent")

type payloadSubject struct {
	ID     int64 `json:"id"`
	Number int   `json:"number"`
}

type payloadAbout struct {
	Action     string          `json:"action"`
	Issue      *payloadSubject `json:"issue"`
	Pull       *payloadSubject `json:"pull_request"`
	Repository payloadSubject  `json:"repository"`
	Run        *struct {
		ID         int64  `json:"id"`
		HeadBranch string `json:"head_branch"`
	} `json:"workflow_run"`
	// A full name in a push, a short one beside RefType in a create or delete.
	Ref     string `json:"ref"`
	RefType string `json:"ref_type"`
}

func (a payloadAbout) branch() string {
	if name, ok := strings.CutPrefix(a.Ref, "refs/heads/"); ok {
		return name
	}
	switch {
	case a.RefType == "branch":
		return a.Ref
	case a.Run != nil:
		return a.Run.HeadBranch
	}
	return ""
}

func readAbout(payload []byte) (about payloadAbout, err error) {
	if err := json.Unmarshal(payload, &about); err != nil {
		return about, fmt.Errorf("read webhook payload: %w", err)
	}
	return about, nil
}

func (a payloadAbout) tellsOfDeletion() bool {
	return a.Action == actionDeleted && (a.Issue != nil || a.Pull != nil)
}

// refuseDeletion asks the record, since the item itself is gone. Without a record nothing says that it was visible.
func (s *WebhookService) refuseDeletion(ctx context.Context, a payloadAbout) error {
	kind, item := model.ThreadKindIssue, a.Issue
	if item == nil {
		kind, item = model.ThreadKindPull, a.Pull
	}
	visible, err := s.webhooks.WasDeletedVisible(ctx, a.Repository.ID, kind, item.Number)
	if err == nil && !visible {
		return ErrHiddenDelivery
	}
	return err
}

// refuseHiddenIssue reads the issue from the payload itself, so that no event about one can skip the check.
func (s *WebhookService) refuseHiddenIssue(ctx context.Context, payload []byte) error {
	about, err := readAbout(payload)
	if err != nil {
		return err
	}
	if about.tellsOfDeletion() {
		return s.refuseDeletion(ctx, about)
	}
	if about.Issue == nil {
		return nil
	}
	public, err := s.webhooks.IssueIsPublic(ctx, about.Issue.ID)
	if err != nil {
		return err
	}
	if !public {
		return ErrHiddenDelivery
	}
	return nil
}

// refuseStored covers what refuseHiddenIssue does, and a pull request, branch or Run that became private after it was let
// out.
func (s *WebhookService) refuseStored(ctx context.Context, d *model.WebhookDelivery) error {
	if err := s.refuseHiddenIssue(ctx, []byte(d.Payload)); err != nil {
		return err
	}
	about, err := readAbout([]byte(d.Payload))
	if err != nil {
		return err
	}
	if branch := about.branch(); branch != "" {
		private, err := s.webhooks.BranchPrivateSince(ctx, about.Repository.ID, branch, d.QueuedAt)
		if err != nil {
			return err
		}
		if private {
			return ErrHiddenDelivery
		}
	}
	if about.Run != nil {
		private, err := s.webhooks.RunIsPrivate(ctx, about.Run.ID)
		if private || errors.Is(err, sql.ErrNoRows) {
			return ErrHiddenDelivery
		}
		if err != nil {
			return err
		}
	}
	if about.Pull == nil || about.tellsOfDeletion() {
		return nil
	}
	private, err := s.webhooks.PullIsPrivate(ctx, about.Pull.ID)
	if private || errors.Is(err, sql.ErrNoRows) {
		return ErrHiddenDelivery
	}
	return err
}

// DispatchPull is Dispatch for an event about a pull request, which goes nowhere while the pull request is private.
func (s *WebhookService) DispatchPull(repoID, pullID int64, event string, payload any) {
	if s == nil {
		return
	}
	private, err := s.webhooks.PullIsPrivate(context.Background(), pullID)
	if err != nil {
		slog.Error("webhook: can't tell whether a pull request is private; not sent", "pull_id", pullID, "event", event, "error", err)
		return
	}
	if !private {
		s.Dispatch(repoID, event, payload)
	}
}

func (s *WebhookService) DispatchAsync(repoID int64, event string, payload any) {
	concurrency.Go("webhook.dispatch."+event, func() { s.Dispatch(repoID, event, payload) })
}

func (s *WebhookService) DispatchPullAsync(repoID, pullID int64, event string, payload any) {
	concurrency.Go("webhook.dispatch."+event, func() { s.DispatchPull(repoID, pullID, event, payload) })
}

// Sends first attempts to one webhook one at a time, in Dispatch order, so a receiver sees opened before the
// review_requested that the same request caused. A slow receiver delays only its own later deliveries.
func (s *WebhookService) enqueue(ctx context.Context, wh model.Webhook, event string, payload []byte, subject model.WebhookSubject) {
	at := time.Now()
	s.queueMu.Lock()
	if s.queues == nil {
		s.queues = map[int64][]queuedDelivery{}
	}
	if len(s.queues[wh.ID]) >= s.queueMax {
		s.queueMu.Unlock()
		s.deferToRetry(ctx, wh, event, payload, subject, at)
		return
	}
	s.queues[wh.ID] = append(s.queues[wh.ID], queuedDelivery{wh, event, payload, subject, at})
	if len(s.queues[wh.ID]) == 1 {
		concurrency.Go("webhook.drain", func() { s.drain(ctx, wh.ID) })
	}
	s.queueMu.Unlock()
}

// Recorded as due now, so the backlog lives in the database rather than in goroutines.
func (s *WebhookService) deferToRetry(ctx context.Context, wh model.Webhook, event string, payload []byte, subject model.WebhookSubject, at time.Time) {
	d := &model.WebhookDelivery{WebhookID: wh.ID, Event: event, Payload: string(payload), Subject: subject, QueuedAt: at, Error: "delivery queue full; sent by the retry worker"}
	if err := s.webhooks.LogDelivery(ctx, d); err != nil {
		slog.Warn("webhook: failed to record a deferred delivery", "webhook_id", wh.ID, "error", err)
		return
	}
	if d.ID == 0 {
		return
	}
	now := time.Now()
	if err := s.webhooks.UpdateDeliveryRetry(ctx, d.ID, &now, 0, 0, d.Error); err != nil {
		slog.Warn("webhook: failed to schedule a deferred delivery", "delivery_id", d.ID, "error", err)
	}
}

// A queued delivery's webhook may have been deleted, disabled or repointed while it waited. A failed read falls back to
// the webhook as Dispatch saw it.
func (s *WebhookService) stillActive(ctx context.Context, queued model.Webhook) (model.Webhook, bool) {
	current, err := s.webhooks.GetByID(ctx, queued.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return queued, false
	}
	if err != nil {
		return queued, true
	}
	return *current, current.Active
}

func (s *WebhookService) drain(ctx context.Context, hookID int64) {
	for {
		s.queueMu.Lock()
		next := s.queues[hookID][0]
		s.queueMu.Unlock()

		s.deliverQueued(ctx, next)

		s.queueMu.Lock()
		rest := s.queues[hookID][1:]
		if len(rest) == 0 {
			delete(s.queues, hookID)
			s.queueMu.Unlock()
			return
		}
		s.queues[hookID] = rest
		s.queueMu.Unlock()
	}
}

// Recovers here, not only around drain: a drain that ends early leaves its queue non-empty, and enqueue then never starts another.
func (s *WebhookService) deliverQueued(ctx context.Context, next queuedDelivery) {
	defer concurrency.Recover("webhook.deliver", "webhook_id", next.hook.ID, "event", next.event)
	if hook, ok := s.stillActive(ctx, next.hook); ok && s.subjectLives(ctx, next.subject) && s.stillShown(ctx, next) {
		s.deliver(ctx, hook, next.event, next.payload, next.subject, next.at)
	}
}

// A failed read withholds the delivery: what is deleted must not leave the server any more.
func (s *WebhookService) subjectLives(ctx context.Context, subject model.WebhookSubject) bool {
	lives, err := s.webhooks.SubjectLives(ctx, subject)
	if err != nil {
		slog.Error("webhook: can't tell whether an item was deleted; not sent", "repo_id", subject.RepoID, "kind", subject.Kind, "number", subject.Number, "error", err)
	}
	return lives
}

func (s *WebhookService) stillShown(ctx context.Context, next queuedDelivery) bool {
	err := s.refuseStored(ctx, &model.WebhookDelivery{Payload: string(next.payload), QueuedAt: next.at})
	if err != nil && !errors.Is(err, ErrHiddenDelivery) {
		slog.Error("webhook: can't tell whether a waiting delivery is about something private; not sent", "webhook_id", next.hook.ID, "event", next.event, "error", err)
	}
	return err == nil
}

// webhookSubject names the item or the Run a payload is about. The one that says an item was deleted has none: it outlives it.
func webhookSubject(repoID int64, payload any) model.WebhookSubject {
	p, _ := payload.(map[string]any)
	if p["action"] == actionDeleted {
		return model.WebhookSubject{}
	}
	for key, kind := range map[string]string{"issue": model.ThreadKindIssue, "pull_request": model.ThreadKindPull} {
		if item, ok := p[key].(map[string]any); ok {
			number, _ := item["number"].(int)
			return model.WebhookSubject{RepoID: repoID, Kind: kind, Number: int64(number)}
		}
	}
	if run, ok := p["workflow_run"].(map[string]any); ok {
		id, _ := run["id"].(int64)
		return model.WebhookSubject{RepoID: repoID, Kind: model.WebhookSubjectRun, Number: id}
	}
	return model.WebhookSubject{}
}

func (s *WebhookService) deliver(ctx context.Context, wh model.Webhook, event string, payload []byte, subject model.WebhookSubject, at time.Time) {
	code, err := s.send(ctx, wh, event, payload)
	recordWebhookDelivery("first", code, err)
	d := &model.WebhookDelivery{
		WebhookID:    wh.ID,
		Event:        event,
		Payload:      string(payload),
		Subject:      subject,
		QueuedAt:     at,
		ResponseCode: code,
		Error:        deliveryError(err),
	}
	if logErr := s.webhooks.LogDelivery(ctx, d); logErr != nil {
		slog.Warn("webhook: failed to log delivery", "webhook_id", wh.ID, "error", logErr)
		return
	}
	if d.ID == 0 {
		return
	}
	if next := nextWebhookRetry(1, code, err); next != nil {
		if retryErr := s.webhooks.UpdateDeliveryRetry(ctx, d.ID, next, 1, code, d.Error); retryErr != nil {
			slog.Warn("webhook: failed to schedule retry", "delivery_id", d.ID, "error", retryErr)
		}
	}
}

func (s *WebhookService) retry(ctx context.Context, wh model.Webhook, d model.WebhookDelivery) {
	if _, err := s.webhooks.GetDeliveryByID(ctx, d.ID); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			slog.Error("webhook: can't tell whether a delivery was erased; not sent", "delivery_id", d.ID, "error", err)
		}
		return
	}
	attempt := d.AttemptCount + 1
	code, err := s.send(ctx, wh, d.Event, []byte(d.Payload))
	recordWebhookDelivery("retry", code, err)
	if retryErr := s.webhooks.UpdateDeliveryRetry(ctx, d.ID, nextWebhookRetry(attempt, code, err), attempt, code, deliveryError(err)); retryErr != nil {
		slog.Warn("webhook: failed to update retry state", "delivery_id", d.ID, "error", retryErr)
	}
}

// err is set only when no response came back.
func (s *WebhookService) send(ctx context.Context, wh model.Webhook, event string, payload []byte) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, wh.URL, bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Cloudzilla-Event", event)
	if wh.Secret != "" {
		req.Header.Set("X-Hub-Signature-256", "sha256="+computeHMAC(payload, wh.Secret))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func recordWebhookDelivery(attempt string, code int, err error) {
	result := "failure"
	if err == nil && code >= 200 && code < 300 {
		result = "success"
	}
	metrics.WebhookDeliveries.WithLabelValues(attempt, result).Inc()
}

func deliveryError(err error) string {
	var blocked *PrivateNetworkError
	var dnsErr *net.DNSError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &blocked):
		return blocked.Error()
	case errors.As(err, &dnsErr):
		// DNSError.Error() names the resolver, an internal address.
		return "lookup " + dnsErr.Name + ": " + dnsErr.Err
	}
	return err.Error()
}

// A private address stays refused until the host's DNS changes, so a retry can't help.
func nextWebhookRetry(attempt, code int, err error) *time.Time {
	var blocked *PrivateNetworkError
	if (err == nil && code >= 200 && code < 300) || errors.As(err, &blocked) || attempt >= webhookMaxAttempts {
		return nil
	}
	t := time.Now().Add(webhookBackoff(attempt))
	return &t
}

func computeHMAC(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func webhookBackoff(attempt int) time.Duration {
	switch {
	case attempt <= 1:
		return 1 * time.Minute
	case attempt == 2:
		return 5 * time.Minute
	case attempt == 3:
		return 30 * time.Minute
	case attempt == 4:
		return 2 * time.Hour
	default:
		return 8 * time.Hour
	}
}

// Waits for the deliveries, so the next tick doesn't list one that is still in flight.
func (s *WebhookService) RetryPending(ctx context.Context) error {
	pending, err := s.webhooks.ListPendingRetry(ctx)
	if err != nil {
		return fmt.Errorf("retry pending list: %w", err)
	}
	metrics.WebhookRetriesDue.Set(float64(len(pending)))
	var wg sync.WaitGroup
	for _, d := range pending {
		wh, err := s.webhooks.GetByID(ctx, d.WebhookID)
		if err != nil {
			_ = s.webhooks.UpdateDeliveryRetry(ctx, d.ID, nil, d.AttemptCount, d.ResponseCode, "webhook deleted")
			continue
		}
		if !wh.Active {
			_ = s.webhooks.UpdateDeliveryRetry(ctx, d.ID, nil, d.AttemptCount, d.ResponseCode, "webhook disabled")
			continue
		}
		if err := s.refuseStored(ctx, &d); errors.Is(err, ErrHiddenDelivery) {
			_ = s.webhooks.UpdateDeliveryRetry(ctx, d.ID, nil, d.AttemptCount, d.ResponseCode, "about something private or deleted; not sent")
			continue
		} else if err != nil {
			slog.Error("webhook: can't tell whether a delivery is about something private; retry put off", "delivery_id", d.ID, "error", err)
			continue
		}
		wg.Go(func() {
			defer concurrency.Recover("webhook.retry", "delivery_id", d.ID)
			s.retry(ctx, *wh, d)
		})
	}
	wg.Wait()
	return nil
}

func (s *WebhookService) RedeliverByID(ctx context.Context, deliveryID, repoID int64) error {
	d, err := s.webhooks.GetDeliveryByID(ctx, deliveryID)
	if err != nil {
		return fmt.Errorf("delivery not found: %w", err)
	}
	wh, err := s.webhooks.GetByID(ctx, d.WebhookID)
	if err != nil {
		return fmt.Errorf("webhook not found: %w", err)
	}
	if wh.RepoID != repoID {
		return fmt.Errorf("forbidden")
	}
	if err := s.refuseStored(ctx, d); err != nil {
		return err
	}
	concurrency.Go("webhook.redeliver", func() { s.retry(context.Background(), *wh, *d) })
	return nil
}

func (s *WebhookService) RedeliverForOrg(ctx context.Context, deliveryID, orgID int64) error {
	d, err := s.webhooks.GetDeliveryByID(ctx, deliveryID)
	if err != nil {
		return fmt.Errorf("delivery not found: %w", err)
	}
	wh, err := s.webhooks.GetByID(ctx, d.WebhookID)
	if err != nil {
		return fmt.Errorf("webhook not found: %w", err)
	}
	if wh.OrgID != orgID {
		return fmt.Errorf("forbidden")
	}
	if err := s.refuseStored(ctx, d); err != nil {
		return err
	}
	concurrency.Go("webhook.redeliver", func() { s.retry(context.Background(), *wh, *d) })
	return nil
}

func (s *WebhookService) UpdateEvents(ctx context.Context, webhookID, repoID int64, events string) error {
	if events == "" {
		return fmt.Errorf("events must not be empty")
	}
	return s.webhooks.UpdateWebhookEvents(ctx, webhookID, repoID, events)
}

func (s *WebhookService) UpdateEventsForOrg(ctx context.Context, webhookID, orgID int64, events string) error {
	if events == "" {
		return fmt.Errorf("events must not be empty")
	}
	return s.webhooks.UpdateWebhookEventsForOrg(ctx, webhookID, orgID, events)
}

// A new hook gets the first three; ping always reaches the hook it greets.
var WebhookEvents = []string{
	"push", "issues", "pull_request", "issue_comment", "create", "delete", "repository",
	"workflow_run", "release", "pull_request_review",
}

// Commits lists at most pushPayloadCommitCap of the commits the update added, oldest first; TotalCommits counts them
// all up to pushPayloadWalkCap.
type PushRef struct {
	Ref          string
	Before       string
	After        string
	Created      bool
	Commits      []PushCommit
	TotalCommits int
}

type PushCommit struct {
	ID          string
	Message     string
	Timestamp   time.Time
	AuthorName  string
	AuthorEmail string
}

func (s *WebhookService) PushPayload(repo model.Repository, pusher string, ref PushRef) map[string]any {
	commits := make([]map[string]any, 0, len(ref.Commits))
	for _, c := range ref.Commits {
		commits = append(commits, map[string]any{
			"id":        c.ID,
			"message":   c.Message,
			"timestamp": c.Timestamp.UTC().Format(time.RFC3339),
			"author":    map[string]any{"name": c.AuthorName, "email": c.AuthorEmail},
		})
	}
	payload := map[string]any{
		"ref":           ref.Ref,
		"before":        ref.Before,
		"after":         ref.After,
		"created":       ref.Created,
		"commits":       commits,
		"total_commits": ref.TotalCommits,
		"pusher":        map[string]any{"name": pusher},
		"repository":    repositoryPayload(repo),
	}
	if len(commits) > 0 {
		payload["head_commit"] = commits[len(commits)-1]
	}
	return payload
}

// refType is "branch" or "tag" and ref the short name.
func (s *WebhookService) RefPayload(repo model.Repository, sender, refType, ref, sha string) map[string]any {
	return map[string]any{
		"ref":        ref,
		"ref_type":   refType,
		"sha":        sha,
		"sender":     map[string]any{"name": sender},
		"repository": repositoryPayload(repo),
	}
}

func (s *WebhookService) CommentPayload(action string, repo model.Repository, c model.Comment, issue *model.Issue, pull *model.PullRequest) map[string]any {
	payload := map[string]any{
		"action": action,
		"comment": map[string]any{
			"id":         c.ID,
			"body":       c.Body,
			"author":     map[string]any{"id": c.AuthorID, "name": c.AuthorName},
			"created_at": c.CreatedAt.UTC().Format(time.RFC3339),
		},
		"repository": repositoryPayload(repo),
	}
	if issue != nil {
		payload["issue"] = s.IssuePayload(action, repo, *issue)["issue"]
	}
	if pull != nil {
		payload["pull_request"] = s.PullPayload(action, repo, *pull)["pull_request"]
	}
	return payload
}

func (s *WebhookService) SynchronizePayload(repo model.Repository, pr model.PullRequest, before, after string) map[string]any {
	payload := s.PullPayload("synchronize", repo, pr)
	payload["before"] = before
	payload["after"] = after
	return payload
}

func (s *WebhookService) RepositoryPayload(action string, repo, old model.Repository) map[string]any {
	changes := map[string]any{}
	if old.Name != repo.Name {
		changes["repository"] = map[string]any{"name": map[string]any{"from": old.Name}}
	}
	if old.OwnerName != repo.OwnerName {
		changes["owner"] = map[string]any{"from": map[string]any{"name": old.OwnerName}}
	}
	return map[string]any{"action": action, "changes": changes, "repository": repositoryPayload(repo)}
}

func (s *WebhookService) PingAsync(wh model.Webhook, key string, scope map[string]any) {
	concurrency.Go("webhook.ping", func() { s.Ping(wh, key, scope) })
}

func (s *WebhookService) Ping(wh model.Webhook, key string, scope map[string]any) {
	payload, err := json.Marshal(map[string]any{
		"zen":     "Keep it logically awesome.",
		"hook_id": wh.ID,
		"hook":    map[string]any{"id": wh.ID, "events": strings.Split(wh.Events, ","), "active": wh.Active},
		key:       scope,
	})
	if err != nil {
		return
	}
	s.deliver(context.Background(), wh, "ping", payload, model.WebhookSubject{}, time.Now())
}

func RepoPingScope(repo model.Repository) map[string]any { return repositoryPayload(repo) }

func OrgPingScope(org model.Organization) map[string]any {
	return map[string]any{"id": org.ID, "name": org.Name}
}

func repositoryPayload(repo model.Repository) map[string]any {
	ownerType := "User"
	if repo.OrgID != 0 {
		ownerType = "Organization"
	}
	return map[string]any{
		"id":             repo.ID,
		"name":           repo.Name,
		"full_name":      repo.OwnerName + "/" + repo.Name,
		"owner":          map[string]any{"name": repo.OwnerName, "type": ownerType},
		"private":        repo.Private,
		"default_branch": repo.DefaultBranch,
	}
}

func (s *WebhookService) IssuePayload(action string, repo model.Repository, issue model.Issue) map[string]any {
	payload := map[string]any{
		"id":     issue.ID,
		"number": issue.Number,
		"title":  issue.Title,
		"state":  string(issue.State),
	}
	if issue.CloseReason != "" {
		payload["close_reason"] = issue.CloseReason
	}
	return map[string]any{
		"action":     action,
		"issue":      payload,
		"repository": repositoryPayload(repo),
	}
}

// DispatchDeleted must come after the deletion is committed: the check in Dispatch looks for its record.
func (s *WebhookService) DispatchDeleted(repo model.Repository, item model.DeletableConversation) {
	var event, key string
	switch item.Kind {
	case model.ThreadKindIssue:
		event, key = "issues", "issue"
	case model.ThreadKindPull:
		event, key = "pull_request", "pull_request"
	default:
		return
	}
	s.Dispatch(repo.ID, event, map[string]any{
		"action":     actionDeleted,
		key:          map[string]any{"id": item.ID, "number": item.Number},
		"repository": repositoryPayload(repo),
	})
}

func (s *WebhookService) PullPayload(action string, repo model.Repository, pr model.PullRequest) map[string]any {
	pull := map[string]any{
		"id":          pr.ID,
		"number":      pr.Number,
		"title":       pr.Title,
		"state":       string(pr.State),
		"head_branch": pr.HeadBranch,
		"base_branch": pr.BaseBranch,
		"head_sha":    pr.HeadSHA,
	}
	if pr.CrossRepo && pr.HeadRepoID != nil {
		pull["head_repo"] = map[string]any{"id": *pr.HeadRepoID, "full_name": pr.HeadRepo, "fork": true}
	}
	return map[string]any{
		"action":       action,
		"pull_request": pull,
		"repository":   repositoryPayload(repo),
	}
}

func (s *WebhookService) ReviewRequestPayload(action string, repo model.Repository, pr model.PullRequest, reviewer *model.User, team *model.Team) map[string]any {
	payload := s.PullPayload(action, repo, pr)
	if reviewer != nil {
		payload["requested_reviewer"] = map[string]any{"id": reviewer.ID, "username": reviewer.Username}
	}
	if team != nil {
		payload["requested_team"] = map[string]any{"id": team.ID, "slug": team.Slug, "name": team.Name, "org": repo.OwnerName}
	}
	return payload
}

// state is the one submitted, which differs from review.State when a Comment left a standing verdict in place.
func (s *WebhookService) ReviewPayload(repo model.Repository, pr model.PullRequest, review model.PullReview, state string, comments []model.PullLineComment) map[string]any {
	published := make([]map[string]any, 0, len(comments))
	for _, c := range comments {
		published = append(published, map[string]any{
			"id": c.ID, "thread_id": c.ThreadID, "path": c.Path, "side": c.DiffSide, "start_line": c.FirstLine(), "line": c.Line, "body": c.Body,
		})
	}
	payload := s.PullPayload("submitted", repo, pr)
	payload["review"] = map[string]any{
		"id":     review.ID,
		"state":  state,
		"body":   review.Body,
		"author": map[string]any{"id": review.AuthorID, "name": review.AuthorName},
	}
	payload["comments"] = published
	return payload
}

func (s *WebhookService) WorkflowRunPayload(repo model.Repository, run model.WorkflowRun, runURL string) map[string]any {
	branch := strings.TrimPrefix(strings.TrimPrefix(run.Ref, "refs/heads/"), "refs/tags/")
	return map[string]any{
		"action": "completed",
		"workflow_run": map[string]any{
			"id":          run.ID,
			"number":      run.Number,
			"name":        run.WorkflowName,
			"path":        run.WorkflowPath,
			"event":       run.Event,
			"attempt":     run.Attempt,
			"status":      "completed",
			"conclusion":  string(run.Status),
			"head_sha":    run.SHA,
			"head_branch": branch,
			"html_url":    runURL,
		},
		"repository": repositoryPayload(repo),
	}
}

func (s *WebhookService) ReleasePayload(action, owner, repoName string, release model.Release) map[string]any {
	return map[string]any{
		"action": action,
		"release": map[string]any{
			"id":            release.ID,
			"tag_name":      release.TagName,
			"name":          release.Name,
			"is_prerelease": release.IsPrerelease,
			"is_draft":      release.IsDraft,
		},
		"repository": map[string]any{
			"id":        release.RepoID,
			"name":      repoName,
			"full_name": owner + "/" + repoName,
			"owner":     map[string]any{"name": owner},
		},
	}
}
