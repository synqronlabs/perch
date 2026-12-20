package provision

import (
	"strings"
	"testing"

	"github.com/synqronlabs/perch/internal/config"
)

func TestMTAScriptDefaults(t *testing.T) {
	source, err := mtaScript(Options{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(source, "local deps = {}") {
		t.Fatalf("script missing deps manifest:\n%s", source)
	}
	if !strings.Contains(source, "return corbie.drop{ reason = \"accepted by perch\" }") {
		t.Fatalf("script missing drop terminal:\n%s", source)
	}
	if strings.Contains(source, "corbie.archive") || strings.Contains(source, "corbie.reject") {
		t.Fatalf("default script has unexpected effects:\n%s", source)
	}
}

func TestMTAScriptPoliciesAndS3(t *testing.T) {
	opts := Options{
		AuthPolicy:               "reject-dmarc-fail",
		RejectMalware:            true,
		RejectHighConfidenceSpam: true,
		Storage: config.StorageConfig{
			Mode: config.StorageS3,
			S3: config.S3Config{
				KeyTemplate: "perch/{{.mailbox.address}}/{{.task.id}}.eml",
			},
		},
	}
	source, err := mtaScript(opts, "perch-example-com")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`local deps = { storage = { "perch-example-com" } }`,
		`if mail.verdicts.has_malware then`,
		`if mail.verdicts.is_spam and mail.verdicts.score >= 10.0 then`,
		`if mail.auth.dmarc.status == "fail" then`,
		`ref = "perch-example-com"`,
		`key = "perch/" .. mail.envelope.rcpt .. "/" .. mail.message.ref .. ".eml"`,
	} {
		if !strings.Contains(source, want) {
			t.Fatalf("script missing %q:\n%s", want, source)
		}
	}
}

func TestMTAScriptRejectsUnknownPolicyAndPlaceholder(t *testing.T) {
	if _, err := mtaScript(Options{AuthPolicy: "bogus"}, ""); err == nil {
		t.Fatal("unknown auth policy was accepted")
	}
	if _, err := luaKeyExpression("perch/{{.mailbox.address}}/{{.bogus}}.eml"); err == nil {
		t.Fatal("unknown key template placeholder was accepted")
	}
}

func TestLuaKeyExpressionLocalAndDomain(t *testing.T) {
	got, err := luaKeyExpression("perch/{{.mailbox.local_part}}/{{.mailbox.domain}}/{{.task.id}}.eml")
	if err != nil {
		t.Fatal(err)
	}
	want := `"perch/" .. mail.route.local_part .. "/" .. mail.route.domain .. "/" .. mail.message.ref .. ".eml"`
	if got != want {
		t.Fatalf("expression = %q, want %q", got, want)
	}
}
