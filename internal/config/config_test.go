package config

import "testing"

func TestS3KeyTemplateValidation(t *testing.T) {
	base := Default()
	base.Storage.Mode = StorageS3
	base.Storage.S3.Bucket = "bucket"
	base.Storage.S3.SecretKey = "secret"
	base.Storage.S3.Prefix = "perch/"
	base.Storage.S3.KeyTemplate = "perch/{{.mailbox.address}}/{{.task.id}}.eml"
	if err := base.Validate(); err != nil {
		t.Fatalf("recipient template rejected: %v", err)
	}
	base.Storage.S3.KeyTemplate = "perch/{{.mailbox.local_part}}/{{.mailbox.domain}}/{{.task.id}}.eml"
	if err := base.Validate(); err != nil {
		t.Fatalf("mailbox local/domain template rejected: %v", err)
	}
	base.Storage.S3.KeyTemplate = "perch/{{.recipient.local}}/{{.recipient.domain}}/{{.task.id}}.eml"
	if err := base.Validate(); err == nil {
		t.Fatal("stale recipient template was accepted")
	}
	base.Storage.S3.KeyTemplate = "perch/{{.mailbox.address}}/{{.bogus}}/{{.task.id}}.eml"
	if err := base.Validate(); err == nil {
		t.Fatal("unknown placeholder was accepted")
	}
	base.Storage.S3.KeyTemplate = "other/{{.mailbox.address}}/{{.task.id}}.eml"
	if err := base.Validate(); err == nil {
		t.Fatal("template outside the configured prefix was accepted")
	}
}

func TestCorbieDefaults(t *testing.T) {
	cfg := Default()
	if cfg.Corbie.SubmissionHost != "smtp.corbie.mx" || cfg.Corbie.SubmissionPort != 587 {
		t.Fatalf("submission defaults = %q:%d", cfg.Corbie.SubmissionHost, cfg.Corbie.SubmissionPort)
	}
	if cfg.Corbie.NotificationURL != "wss://nats.corbie.sh" {
		t.Fatalf("notification URL = %q", cfg.Corbie.NotificationURL)
	}
	if cfg.Corbie.FeedbackURL != "https://api.corbie.sh" {
		t.Fatalf("feedback URL = %q", cfg.Corbie.FeedbackURL)
	}
}

func TestCorbieListenerValidation(t *testing.T) {
	cfg := Default()
	cfg.Corbie.Listeners = []ListenerConfig{{ID: "l1", Kind: "mta", Username: "crb_mta_x", SecretValue: "secret"}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid listener rejected: %v", err)
	}
	cfg.Corbie.Listeners = []ListenerConfig{{ID: "l1", Kind: "mta", SecretValue: "secret"}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("listener without username was accepted")
	}
	cfg.Corbie.Listeners = []ListenerConfig{{ID: "l1", Kind: "bogus", Username: "crb_x", SecretValue: "secret"}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("listener with invalid kind was accepted")
	}
}
