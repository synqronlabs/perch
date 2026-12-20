package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/synqronlabs/corbie-go/v2/mail/notify"
	"github.com/synqronlabs/perch/internal/config"
	"github.com/synqronlabs/perch/internal/hub"
	"github.com/synqronlabs/perch/internal/password"
	"github.com/synqronlabs/perch/internal/store"
)

const inboundRaw = "From: Sender <sender@example.net>\r\nTo: user@example.com\r\nSubject: Inbound hello\r\nDate: Thu, 22 Oct 2026 03:00:00 +0000\r\nMessage-ID: <inbound@example.net>\r\n\r\nsearchable inbound body\r\n"

func TestHandleAccepted(t *testing.T) {
	raw := []byte(inboundRaw)
	sum := sha256.Sum256(raw)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			t.Error("missing authorization header")
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	st, err := store.Open(filepath.Join(cfg.DataDir, "perch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	hash, err := password.Hash("secret")
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.CreateAccount(context.Background(), "user@example.com", "User", hash)
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := st.MailboxByName(context.Background(), account.ID, "INBOX")
	if err != nil {
		t.Fatal(err)
	}
	h := hub.New()
	wake, unsubscribe := h.Subscribe(inbox.ID)
	defer unsubscribe()
	ingester := New(cfg, st, nil, h, nil)
	err = ingester.handleAccepted(context.Background(), &notify.AcceptedMessage{
		TaskID: "task-inbound-1", AcceptedAtUTC: time.Now().Unix(),
		Envelope: notify.Envelope{RcptTo: []string{"user@example.com"}},
		Message:  notify.MessageSummary{Subject: "Inbound hello", MessageID: "inbound@example.net"},
		RawEmail: notify.RawEmail{
			URL: server.URL, AccessToken: "test-token", TokenType: "Bearer",
			SizeBytes: int64(len(raw)), SHA256Hex: hex.EncodeToString(sum[:]),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-wake:
	case <-time.After(time.Second):
		t.Fatal("hub was not notified")
	}
	count, err := st.MessageCount(context.Background(), inbox.ID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("message count = %d", count)
	}
	candidates, err := st.FTSCandidates(context.Background(), inbox.ID, "searchable", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 {
		t.Fatalf("fts candidates = %v", candidates)
	}
	// A redelivery of the same task must be a no-op.
	if err := ingester.handleAccepted(context.Background(), &notify.AcceptedMessage{
		TaskID:   "task-inbound-1",
		Envelope: notify.Envelope{RcptTo: []string{"user@example.com"}},
		RawEmail: notify.RawEmail{URL: server.URL, AccessToken: "test-token", SizeBytes: int64(len(raw)), SHA256Hex: hex.EncodeToString(sum[:])},
	}); err != nil {
		t.Fatal(err)
	}
	count, _ = st.MessageCount(context.Background(), inbox.ID)
	if count != 1 {
		t.Fatalf("duplicate task created %d messages", count)
	}
}

func TestMailboxAddressFromKey(t *testing.T) {
	template := "perch/{{.mailbox.address}}/{{.task.id}}.eml"
	got, err := mailboxAddressFromKey(template, "perch/User@Example.com/abc-123.eml")
	if err != nil {
		t.Fatal(err)
	}
	if got != "user@example.com" {
		t.Fatalf("address = %q", got)
	}
	if _, err := mailboxAddressFromKey(template, "wrong/User@Example.com/abc.eml"); err == nil {
		t.Fatal("mismatched key was accepted")
	}
	legacy := "perch/{{.recipient.local}}/{{.recipient.domain}}/{{.task.id}}.eml"
	got, err = mailboxAddressFromKey(legacy, "perch/User/Example.com/abc-123.eml")
	if err != nil || got != "user@example.com" {
		t.Fatalf("legacy address = %q, err = %v", got, err)
	}
}

func TestSubmissionEvents(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	st, err := store.Open(filepath.Join(cfg.DataDir, "perch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	hash, err := password.Hash("secret")
	if err != nil {
		t.Fatal(err)
	}
	account, err := st.CreateAccount(context.Background(), "user@example.com", "User", hash)
	if err != nil {
		t.Fatal(err)
	}
	ingester := New(cfg, st, nil, hub.New(), nil)
	err = ingester.handleSubmissionAccepted(context.Background(), &notify.AcceptedMessage{
		TaskID: "out-task-1", MessageRef: "out-ref-1",
		AcceptedAtUTC: time.Now().Unix(),
		Envelope:      notify.Envelope{MailFrom: "user@example.com", RcptTo: []string{"dest@example.net"}},
		Message:       notify.MessageSummary{Subject: "Outbound test"},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = ingester.handleSubmissionAccepted(context.Background(), &notify.AcceptedMessage{
		TaskID: "out-task-2", MessageRef: "out-ref-1",
		AcceptedAtUTC: time.Now().Unix(),
		Envelope:      notify.Envelope{MailFrom: "b+token@bounces.example.com", RcptTo: []string{"second@example.net"}},
		Message:       notify.MessageSummary{Subject: "Outbound test", From: []string{"User <user@example.com>"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = ingester.handleSubmissionAttempt(context.Background(), &notify.AttemptEvent{
		MessageRef: "out-ref-1", TaskID: "out-task-1", Status: notify.StatusDelivered,
		Attempt: 1, SMTPCode: 250, EnhancedStatusCode: "2.0.0", RemoteResponse: "ok",
		OccurredAtUTC: time.Now().Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := st.ListOutbound(context.Background(), account.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Status != "delivered" || rows[0].Subject != "Outbound test" {
		t.Fatalf("outbound = %+v", rows)
	}
	if len(rows[0].Recipients) != 2 {
		t.Fatalf("outbound recipients = %v, want both accepted recipients", rows[0].Recipients)
	}
	if rows[0].FromAddress != "user@example.com" {
		t.Fatalf("outbound sender = %q, want original From mailbox", rows[0].FromAddress)
	}
	if rows[0].AccountID == 0 {
		t.Fatal("outbound account was not resolved from the original sender")
	}
}

func TestFaultEventIsLoggedWithoutError(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	st, err := store.Open(filepath.Join(cfg.DataDir, "perch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	ingester := New(cfg, st, nil, hub.New(), nil)
	err = ingester.handleEvent(context.Background(), "mta", notify.Event{
		Kind: notify.KindFault,
		Fault: &notify.FaultEvent{
			MessageRef: "fault-ref", ListenerID: "listener-1", Recipient: "user@example.com",
			ScriptRevision: 2, Fault: notify.RoutingFault{Reason: "runtime_error", Message: "boom"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestS3AttemptBindsKeyAndEvictsLocalData(t *testing.T) {
	raw := []byte(inboundRaw)
	sum := sha256.Sum256(raw)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(raw)
	}))
	defer server.Close()

	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Storage.Mode = config.StorageS3
	cfg.Storage.S3.Spool = false
	st, err := store.Open(filepath.Join(cfg.DataDir, "perch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	hash, err := password.Hash("secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAccount(context.Background(), "user@example.com", "User", hash); err != nil {
		t.Fatal(err)
	}
	ingester := New(cfg, st, nil, hub.New(), nil)
	if err := ingester.handleAccepted(context.Background(), &notify.AcceptedMessage{
		TaskID: "task-s3-1", AcceptedAtUTC: time.Now().Unix(),
		Envelope: notify.Envelope{RcptTo: []string{"user@example.com"}},
		Message:  notify.MessageSummary{Subject: "Inbound hello", MessageID: "inbound@example.net"},
		RawEmail: notify.RawEmail{
			URL: server.URL, AccessToken: "test-token", TokenType: "Bearer",
			SizeBytes: int64(len(raw)), SHA256Hex: hex.EncodeToString(sum[:]),
		},
	}); err != nil {
		t.Fatal(err)
	}
	msg, err := st.MessageByTaskID(context.Background(), "task-s3-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RawBlob(context.Background(), msg.ID); err != nil {
		t.Fatalf("initial local blob unavailable: %v", err)
	}
	key := "perch/user@example.com/s3-task-s3-1.eml"
	if err := ingester.handleAttempt(context.Background(), &notify.AttemptEvent{
		Channel: notify.ChannelS3, TaskID: "s3-task", CorrelationID: "task-s3-1",
		Status: notify.StatusDelivered, ObjectKey: key, MessageRef: "ref",
	}); err != nil {
		t.Fatal(err)
	}
	bound, err := st.MessageByTaskID(context.Background(), "task-s3-1")
	if err != nil {
		t.Fatal(err)
	}
	if bound.S3Key != key {
		t.Fatalf("s3 key = %q, want %q", bound.S3Key, key)
	}
	if _, _, err := st.RawBlob(context.Background(), bound.ID); !errors.Is(err, store.ErrBlobUnavailable) {
		t.Fatalf("local blob after S3 delivery: err = %v, want ErrBlobUnavailable", err)
	}
}
