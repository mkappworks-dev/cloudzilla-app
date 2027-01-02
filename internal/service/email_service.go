package service

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"html"
	"mime"
	"net"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mkappworks-dev/cloudzilla-app/internal/config"
	"github.com/mkappworks-dev/cloudzilla-app/internal/model"
)

type EmailService struct {
	cfg     config.SMTPConfig
	timeout time.Duration
	// Fields only so tests can set them: port 465 can't be bound there. Nil rootCAs means the system's.
	implicitTLS bool
	rootCAs     *x509.CertPool
	baseURL     string
	unsub       unsubscribeKeys
	// Tests swap send and deliver to observe what is sent.
	send    func(to, subject, htmlBody string) error
	deliver func(Email) error
}

type Email struct {
	To, Subject, HTML string
	Headers           [][2]string
}

func NewEmailService(cfg config.SMTPConfig) *EmailService {
	s := &EmailService{cfg: cfg, timeout: 30 * time.Second, implicitTLS: cfg.ImplicitTLS()}
	s.send = s.Send
	s.deliver = s.Deliver
	return s
}

// WithLinks makes notification email link to baseURL and sign unsubscribe links with secret, which
// NotificationService.WithUnsubscribeLinks must share.
func (s *EmailService) WithLinks(baseURL, secret string) *EmailService {
	s.baseURL = strings.TrimRight(baseURL, "/")
	s.unsub = newUnsubscribeKeys(secret)
	return s
}

func (s *EmailService) Send(to, subject, htmlBody string) error {
	return s.Deliver(Email{To: to, Subject: subject, HTML: htmlBody})
}

// headerValue keeps a value on one line: a CR or LF would start a header of the caller's choosing.
func headerValue(v string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(v)
}

// Deliver does what smtp.SendMail does, but under one deadline: anonymous
// visitors can trigger mail, and a stalled server would otherwise pin a
// goroutine forever.
func (s *EmailService) Deliver(m Email) error {
	if !s.Enabled() {
		return nil
	}
	to := m.To
	var hdr strings.Builder
	fmt.Fprintf(&hdr, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\n", headerValue(s.cfg.From), headerValue(to),
		mime.QEncoding.Encode("utf-8", headerValue(m.Subject)), time.Now().Format(time.RFC1123Z))
	for _, h := range m.Headers {
		fmt.Fprintf(&hdr, "%s: %s\r\n", h[0], headerValue(h[1]))
	}
	msg := hdr.String() + "MIME-Version: 1.0\r\nContent-Type: text/html; charset=UTF-8\r\n\r\n" + m.HTML

	c, err := s.connect()
	if err != nil {
		return err
	}
	defer func() { _ = c.Close() }()

	if ok, _ := c.Extension("AUTH"); ok {
		if err := c.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, s.cfg.Host)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.cfg.From); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func (s *EmailService) connect() (*smtp.Client, error) {
	addr := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	deadline := time.Now().Add(s.timeout)
	conn, err := (&net.Dialer{Deadline: deadline}).Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	c, err := s.newClient(conn, addr, deadline)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return c, nil
}

func (s *EmailService) newClient(conn net.Conn, addr string, deadline time.Time) (*smtp.Client, error) {
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	tlsConfig := &tls.Config{ServerName: s.cfg.Host, RootCAs: s.rootCAs, MinVersion: tls.VersionTLS12}
	if s.implicitTLS {
		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.Handshake(); err != nil {
			return nil, fmt.Errorf("smtp.tls is on, but the TLS handshake with %s failed: %w", addr, err)
		}
		return smtp.NewClient(tlsConn, s.cfg.Host)
	}
	c, err := smtp.NewClient(conn, s.cfg.Host)
	if err != nil {
		return nil, err
	}
	// Extension hides a failed greeting, which would read as a server without STARTTLS.
	if err := c.Hello("localhost"); err != nil {
		return nil, err
	}
	offered, _ := c.Extension("STARTTLS")
	switch {
	case offered:
		if err := c.StartTLS(tlsConfig); err != nil {
			if s.cfg.TLS {
				return nil, fmt.Errorf("smtp.tls is on, but STARTTLS with %s failed: %w", addr, err)
			}
			return nil, err
		}
	case s.cfg.TLS:
		return nil, fmt.Errorf("smtp.tls is on, but %s does not offer STARTTLS, so no email was sent", addr)
	}
	return c, nil
}

func (s *EmailService) SendNotification(ctx context.Context, user *model.User, notif *model.Notification) error {
	if !wantsEmail(user, notif.Type, model.EmailDigestImmediate) {
		return nil
	}
	subject, body := formatNotifEmail(notif, s.baseURL)
	body += s.notifFooter(user, notif)
	return s.deliver(Email{To: user.Email, Subject: subject, HTML: body, Headers: s.notifHeaders(user, notif)})
}

func (s *EmailService) SendDigest(u *model.User, mode string, notifs []model.Notification) error {
	var sb strings.Builder
	fmt.Fprintf(&sb, "<h2>Hello %s,</h2><p>Here are your unread notifications:</p><ul>", html.EscapeString(u.Username))
	for _, n := range notifs {
		if n.RepoID == 0 {
			fmt.Fprintf(&sb, "<li><a href=\"%s\">%s</a> — %s</li>",
				html.EscapeString(s.baseURL+n.SubjectURL), html.EscapeString(n.ActorName), string(n.Type))
			continue
		}
		fmt.Fprintf(&sb, "<li><a href=\"%s\">%s/%s #%d</a> — %s by %s</li>",
			html.EscapeString(s.baseURL+n.SubjectURL), html.EscapeString(n.OwnerName), html.EscapeString(n.RepoName), n.SubjectID,
			string(n.Type), html.EscapeString(n.ActorName))
	}
	sb.WriteString("</ul>")
	all := &model.Notification{UserID: u.ID}
	sb.WriteString(s.notifFooter(u, all))
	headers := [][2]string{{"Message-ID", fmt.Sprintf("<digest-%d-%d@%s>", u.ID, time.Now().UnixNano(), s.mailHost())}}
	headers = append(headers, s.unsubscribeHeaders(u, all)...)
	return s.deliver(Email{To: u.Email, Subject: fmt.Sprintf("Your %s Cloudzilla digest", mode), HTML: sb.String(), Headers: headers})
}

func (s *EmailService) mailHost() string {
	if u, err := url.Parse(s.baseURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "cloudzilla.invalid"
}

// threadRef is the Message-ID every email about n's thread replies to, so mail clients group them. It names the
// repo by ID, which a rename or transfer keeps. Empty when n names no thread.
func (s *EmailService) threadRef(n *model.Notification) string {
	if n.SubjectKind == "" {
		return ""
	}
	return fmt.Sprintf("<repo-%d/%s/%d@%s>", n.RepoID, n.SubjectKind, n.SubjectID, s.mailHost())
}

func (s *EmailService) unsubscribeURL(u *model.User, n *model.Notification) string {
	t := UnsubscribeTarget{UserID: u.ID}
	if n.SubjectKind != "" {
		t.RepoID, t.Kind, t.Number = n.RepoID, n.SubjectKind, n.SubjectID
	}
	return s.baseURL + "/notifications/unsubscribe/" + s.unsub.token(t)
}

// unsubscribeHeaders are RFC 8058's one-click pair; mail providers POST to the URL without a session.
func (s *EmailService) unsubscribeHeaders(u *model.User, n *model.Notification) [][2]string {
	if len(s.unsub.key) == 0 {
		return nil
	}
	return [][2]string{
		{"List-Unsubscribe", "<" + s.unsubscribeURL(u, n) + ">"},
		{"List-Unsubscribe-Post", "List-Unsubscribe=One-Click"},
	}
}

func (s *EmailService) notifHeaders(u *model.User, n *model.Notification) [][2]string {
	host := s.mailHost()
	var h [][2]string
	if ref := s.threadRef(n); ref != "" {
		h = append(h,
			[2]string{"Message-ID", fmt.Sprintf("<repo-%d/%s/%d/notification-%d@%s>", n.RepoID, n.SubjectKind, n.SubjectID, n.ID, host)},
			[2]string{"In-Reply-To", ref},
			[2]string{"References", ref})
	} else {
		h = append(h, [2]string{"Message-ID", fmt.Sprintf("<notification-%d@%s>", n.ID, host)})
	}
	if n.RepoID != 0 {
		h = append(h, [2]string{"List-ID", fmt.Sprintf("%s/%s <%s.%s.%s>", n.OwnerName, n.RepoName, n.RepoName, n.OwnerName, host)})
	}
	return append(h, s.unsubscribeHeaders(u, n)...)
}

func (s *EmailService) notifFooter(u *model.User, n *model.Notification) string {
	links := []string{}
	if n.SubjectURL != "" {
		links = append(links, fmt.Sprintf(`<a href="%s">View it on Cloudzilla</a>`, html.EscapeString(s.baseURL+n.SubjectURL)))
	}
	if len(s.unsub.key) != 0 {
		label := "Unsubscribe from all notification email"
		if n.SubjectKind != "" {
			label = "Mute this thread"
		}
		links = append(links, fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(s.unsubscribeURL(u, n)), label))
	}
	links = append(links, fmt.Sprintf(`<a href="%s">Notification settings</a>`, html.EscapeString(s.baseURL+"/settings#notifications")))
	return `<hr style="border:none;border-top:1px solid #ddd;margin:24px 0 12px"><p style="color:#666;font-size:12px">` +
		strings.Join(links, " · ") + `</p>`
}

// SendSecurityNotice mails u about a change to how their account signs in. It
// ignores notification preferences: muting it would hide a takeover.
func (s *EmailService) SendSecurityNotice(u *model.User, subject, htmlBody string) error {
	if u.Email == "" {
		return nil
	}
	return s.send(u.Email, subject, htmlBody)
}

// The immediate path and the digest job share this gate so the per-type toggles apply to both.
func wantsEmail(u *model.User, t model.NotificationType, digestMode string) bool {
	if !u.EmailNotifications || u.Email == "" || u.EmailDigest != digestMode || u.Suspended() {
		return false
	}
	switch t {
	case model.NotifMention:
		return u.NotifyMention
	case model.NotifPRReview:
		return u.NotifyPRReview
	}
	return true
}

// secretAlertSummary is "N secrets" for a digest and "a secret (type)" for one alert.
func secretAlertSummary(n *model.Notification) string {
	if strings.HasSuffix(n.SubjectTitle, " secrets") {
		return n.SubjectTitle
	}
	return "a secret (" + n.SubjectTitle + ")"
}

// A mention older than subject_kind is called a thread.
func mentionThreadKind(kind string) string {
	switch kind {
	case model.ThreadKindIssue:
		return "issue"
	case model.ThreadKindPull:
		return "pull request"
	case model.ThreadKindDiscussion:
		return "discussion"
	}
	return "thread"
}

func formatNotifEmail(n *model.Notification, base string) (subject, body string) {
	m := *n
	m.SubjectURL = html.EscapeString(base + n.SubjectURL)
	n = &m
	actor := html.EscapeString(n.ActorName)
	owner := html.EscapeString(n.OwnerName)
	repo := html.EscapeString(n.RepoName)
	switch n.Type {
	case model.NotifIssueComment:
		subject = fmt.Sprintf("[%s/%s] New comment on issue #%d", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> commented on issue <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifPRComment:
		subject = fmt.Sprintf("[%s/%s] New comment on pull request #%d", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> commented on pull request <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifIssueClosed:
		subject = fmt.Sprintf("[%s/%s] Issue #%d closed", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> closed issue <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifIssueReopened:
		subject = fmt.Sprintf("[%s/%s] Issue #%d reopened", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> reopened issue <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifPRMerged:
		subject = fmt.Sprintf("[%s/%s] Pull request #%d merged", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> merged pull request <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifPRClosed:
		subject = fmt.Sprintf("[%s/%s] Pull request #%d closed", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> closed pull request <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifPRReview:
		subject = fmt.Sprintf("[%s/%s] New review on pull request #%d", n.OwnerName, n.RepoName, n.SubjectID)
		body = fmt.Sprintf("<p><strong>%s</strong> reviewed pull request <a href=\"%s\">#%d</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, owner, repo)
	case model.NotifMention:
		what := mentionThreadKind(n.SubjectKind)
		subject = fmt.Sprintf("[%s/%s] %s mentioned you in %s #%d", n.OwnerName, n.RepoName, n.ActorName, what, n.SubjectID)
		link := fmt.Sprintf("#%d", n.SubjectID)
		if n.SubjectTitle != "" {
			subject += ": " + n.SubjectTitle
			link += " " + html.EscapeString(n.SubjectTitle)
		}
		body = fmt.Sprintf("<p><strong>%s</strong> mentioned you in %s <a href=\"%s\">%s</a> in %s/%s.</p>",
			actor, what, n.SubjectURL, link, owner, repo)
	case model.NotifRepoTransfer:
		subject = fmt.Sprintf("[%s/%s] %s wants to transfer this repository to you", n.OwnerName, n.RepoName, n.ActorName)
		body = fmt.Sprintf("<p><strong>%s</strong> wants to transfer %s/%s to you. Nothing moves until you <a href=\"%s\">accept it</a>, and the offer expires in %d days.</p>",
			actor, owner, repo, n.SubjectURL, int(RepoTransferTTL.Hours()/24))
	case model.NotifSecretAlert:
		subject = fmt.Sprintf("[%s/%s] Secret scanning alert", n.OwnerName, n.RepoName)
		body = fmt.Sprintf("<p>Secret scanning found %s in %s/%s. <a href=\"%s\">Review it</a>.</p>",
			html.EscapeString(secretAlertSummary(n)), owner, repo, n.SubjectURL)
	case model.NotifSecretAllowed:
		subject = fmt.Sprintf("[%s/%s] A secret was allowed", n.OwnerName, n.RepoName)
		body = fmt.Sprintf("<p><strong>%s</strong> allowed a flagged secret to be pushed to %s/%s. <a href=\"%s\">See the alert</a>.</p>",
			actor, owner, repo, n.SubjectURL)
	case model.NotifTokenRevoked:
		subject = fmt.Sprintf("[%s/%s] Your access token was revoked", n.OwnerName, n.RepoName)
		body = fmt.Sprintf("<p>Your access token <strong>%s</strong> appeared in %s/%s and was revoked. <a href=\"%s\">Create a new one</a> if you still need it.</p>",
			html.EscapeString(n.SubjectTitle), owner, repo, n.SubjectURL)
	case model.NotifReviewRequested:
		subject = fmt.Sprintf("[%s/%s] Review requested on pull request #%d: %s", n.OwnerName, n.RepoName, n.SubjectID, n.SubjectTitle)
		body = fmt.Sprintf("<p><strong>%s</strong> requested your review on pull request <a href=\"%s\">#%d %s</a> in %s/%s.</p>",
			actor, n.SubjectURL, n.SubjectID, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifAssigned:
		what := "issue"
		if n.SubjectKind == model.ThreadKindPull {
			what = "pull request"
		}
		subject = fmt.Sprintf("[%s/%s] You were assigned to %s #%d: %s", n.OwnerName, n.RepoName, what, n.SubjectID, n.SubjectTitle)
		body = fmt.Sprintf("<p><strong>%s</strong> assigned you to %s <a href=\"%s\">#%d %s</a> in %s/%s.</p>",
			actor, what, n.SubjectURL, n.SubjectID, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifRunFailed:
		subject = fmt.Sprintf("[%s/%s] Run #%d failed: %s", n.OwnerName, n.RepoName, n.SubjectID, n.SubjectTitle)
		body = fmt.Sprintf("<p>Run <a href=\"%s\">#%d</a> (%s) failed in %s/%s.</p>",
			n.SubjectURL, n.SubjectID, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifDeploymentReview:
		subject = fmt.Sprintf("[%s/%s] Run #%d waits for your review: %s", n.OwnerName, n.RepoName, n.SubjectID, n.SubjectTitle)
		body = fmt.Sprintf("<p>Run <a href=\"%s\">#%d</a> (%s) in %s/%s waits for your review before it deploys.</p>",
			n.SubjectURL, n.SubjectID, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifAutoMergeDisabled:
		subject = fmt.Sprintf("[%s/%s] Auto-merge turned off on pull request #%d: %s", n.OwnerName, n.RepoName, n.SubjectID, n.SubjectTitle)
		body = fmt.Sprintf("<p><strong>%s</strong> changed the allowed merge methods, so the auto-merge you turned on for pull request <a href=\"%s\">#%d %s</a> in %s/%s will not run. Turn it on again with an allowed method.</p>",
			actor, n.SubjectURL, n.SubjectID, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifLeftMergeQueue:
		subject = fmt.Sprintf("[%s/%s] Pull request #%d left the merge queue: %s", n.OwnerName, n.RepoName, n.SubjectID, n.SubjectTitle)
		body = fmt.Sprintf("<p>Pull request <a href=\"%s\">#%d %s</a> in %s/%s left the merge queue without merging. Its activity says why.</p>",
			n.SubjectURL, n.SubjectID, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifMirrorFailed:
		subject = fmt.Sprintf("[%s/%s] Mirror sync is failing", n.OwnerName, n.RepoName)
		body = fmt.Sprintf("<p>The mirror %s/%s stopped syncing: %s</p><p>It retries with backoff. <a href=\"%s\">Check the mirror settings</a>.</p>",
			owner, repo, html.EscapeString(n.SubjectTitle), n.SubjectURL)
	case model.NotifBranchInvite:
		subject = fmt.Sprintf("[%s/%s] %s invited you to the private branch %s", n.OwnerName, n.RepoName, n.ActorName, n.SubjectTitle)
		body = fmt.Sprintf("<p><strong>%s</strong> invited you to the private branch <a href=\"%s\">%s</a> in %s/%s. Its pull requests and the branches built on it are open to you too.</p>",
			actor, n.SubjectURL, html.EscapeString(n.SubjectTitle), owner, repo)
	case model.NotifContributorApproved:
		subject = fmt.Sprintf("[%s/%s] %s approved you as a contributor", n.OwnerName, n.RepoName, n.ActorName)
		body = fmt.Sprintf("<p><strong>%s</strong> approved you as a contributor to <a href=\"%s\">%s/%s</a>. You can contribute where the repository asks for approval. Pushing to it still needs write access.</p>",
			actor, n.SubjectURL, owner, repo)
	case model.NotifDeletionRequested:
		subject = fmt.Sprintf("[%s/%s] %s asks to delete %s", n.OwnerName, n.RepoName, n.ActorName, n.SubjectTitle)
		body = fmt.Sprintf("<p><strong>%s</strong> asks to delete <a href=\"%s\">%s</a> in %s/%s. Nothing is deleted until an administrator does it.</p>",
			actor, n.SubjectURL, n.SubjectTitle, owner, repo)
	case model.NotifDeletionApproved:
		subject = fmt.Sprintf("[%s/%s] Deleted: %s", n.OwnerName, n.RepoName, n.SubjectTitle)
		body = fmt.Sprintf("<p>An administrator of %s/%s deleted %s, as you asked.</p>", owner, repo, n.SubjectTitle)
	case model.NotifDeletionDeclined:
		subject = fmt.Sprintf("[%s/%s] Not deleted: %s", n.OwnerName, n.RepoName, n.SubjectTitle)
		body = fmt.Sprintf("<p>An administrator of %s/%s declined your request to delete <a href=\"%s\">%s</a>. If they wrote an answer, you can read it there.</p>",
			owner, repo, n.SubjectURL, n.SubjectTitle)
	case model.NotifFollowed:
		subject = fmt.Sprintf("%s started following you", n.ActorName)
		body = fmt.Sprintf("<p><a href=\"%s\"><strong>%s</strong></a> started following you.</p>", n.SubjectURL, actor)
	default:
		subject = fmt.Sprintf("[%s/%s] New notification", n.OwnerName, n.RepoName)
		body = fmt.Sprintf("<p>You have a new notification from <strong>%s</strong> in %s/%s: <a href=\"%s\">view</a>.</p>",
			actor, owner, repo, n.SubjectURL)
	}
	return subject, body
}

func (s *EmailService) Enabled() bool {
	return s.cfg.Host != ""
}

func (s *EmailService) SendSignupLink(to, link string) error {
	subject, body := signupLinkEmail(link)
	return s.Send(to, subject, body)
}

func (s *EmailService) SendAccountExists(to, loginURL string) error {
	subject, body := accountExistsEmail(loginURL)
	return s.Send(to, subject, body)
}

func signupLinkEmail(link string) (subject, body string) {
	return "Finish creating your Cloudzilla account", fmt.Sprintf(
		`<p>Someone asked to create a Cloudzilla account with this email address.</p>`+
			`<p><a href="%s">Choose a username and password</a> to finish. The link works once and expires in 24 hours.</p>`+
			`<p>If this wasn't you, ignore this email.</p>`,
		html.EscapeString(link))
}

func accountExistsEmail(loginURL string) (subject, body string) {
	return "You already have a Cloudzilla account", fmt.Sprintf(
		`<p>Someone asked to create a Cloudzilla account with this email address, but it already has one.</p>`+
			`<p><a href="%s">Sign in</a> instead.</p>`+
			`<p>If this wasn't you, ignore this email.</p>`,
		html.EscapeString(loginURL))
}
