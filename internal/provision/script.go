package provision

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/synqronlabs/perch/internal/config"
)

// mtaScript builds the Lua routing script that applies the perch policies on
// an MTA listener, archives to S3 when configured, and drops mail for ingest
// through the notification stream.
func mtaScript(opts Options, storageRefName string) (string, error) {
	var b strings.Builder
	if opts.Storage.Mode == config.StorageS3 {
		if strings.TrimSpace(storageRefName) == "" {
			return "", errors.New("provision: S3 archiving requires a storage integration reference")
		}
		fmt.Fprintf(&b, "local deps = { storage = { %s } }\n\n", luaQuote(storageRefName))
	} else {
		b.WriteString("local deps = {}\n\n")
	}
	b.WriteString("function handle(mail, corbie)\n")

	if opts.RejectMalware {
		b.WriteString("  if mail.verdicts.has_malware then\n")
		b.WriteString("    return corbie.reject{ code = 550, enhanced = \"5.7.1\", text = \"Message contains malware\" }\n")
		b.WriteString("  end\n")
	}
	if opts.RejectHighConfidenceSpam {
		b.WriteString("  if mail.verdicts.is_spam and mail.verdicts.score >= 10.0 then\n")
		b.WriteString("    return corbie.reject{ code = 550, enhanced = \"5.7.1\", text = \"Message rejected as high-confidence spam\" }\n")
		b.WriteString("  end\n")
	}
	switch strings.ToLower(strings.TrimSpace(opts.AuthPolicy)) {
	case "", "none":
	case "reject-dmarc-fail":
		b.WriteString("  if mail.auth.dmarc.status == \"fail\" then\n")
		b.WriteString("    return corbie.reject{ code = 550, enhanced = \"5.7.1\", text = \"Message rejected by DMARC policy\" }\n")
		b.WriteString("  end\n")
	case "reject-spf-fail":
		b.WriteString("  if mail.auth.spf.status == \"fail\" then\n")
		b.WriteString("    return corbie.reject{ code = 550, enhanced = \"5.7.1\", text = \"Message rejected by SPF policy\" }\n")
		b.WriteString("  end\n")
	case "reject-unauthenticated":
		b.WriteString("  if mail.auth.dmarc.status ~= \"pass\" then\n")
		b.WriteString("    return corbie.reject{ code = 550, enhanced = \"5.7.1\", text = \"Message rejected: DMARC did not pass\" }\n")
		b.WriteString("  end\n")
	default:
		return "", fmt.Errorf("unknown auth policy %q", opts.AuthPolicy)
	}

	if opts.Storage.Mode == config.StorageS3 {
		keyExpr, err := luaKeyExpression(opts.Storage.S3.KeyTemplate)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "  corbie.archive:s3{\n    ref = %s,\n    key = %s,\n  }\n", luaQuote(storageRefName), keyExpr)
	}
	b.WriteString("  return corbie.drop{ reason = \"accepted by perch\" }\n")
	b.WriteString("end\n")
	return b.String(), nil
}

// luaKeyExpression converts a perch storage.s3.key_template into a Lua string
// expression over the Corbie MTA facts.
func luaKeyExpression(template string) (string, error) {
	if strings.TrimSpace(template) == "" {
		return "", errors.New("storage.s3.key_template is empty")
	}
	var parts []string
	rest := template
	for {
		start := strings.Index(rest, "{{.")
		if start < 0 {
			if rest != "" {
				parts = append(parts, luaQuote(rest))
			}
			break
		}
		if start > 0 {
			parts = append(parts, strconv.Quote(rest[:start]))
		}
		end := strings.Index(rest[start:], "}}")
		if end < 0 {
			return "", fmt.Errorf("storage.s3.key_template has an unterminated placeholder: %q", template)
		}
		name := strings.TrimSpace(rest[start+3 : start+end])
		expr, err := keyTemplateExpression(name)
		if err != nil {
			return "", err
		}
		parts = append(parts, expr)
		rest = rest[start+end+2:]
	}
	if len(parts) == 0 {
		return "", errors.New("storage.s3.key_template produces an empty key")
	}
	return strings.Join(parts, " .. "), nil
}

func keyTemplateExpression(name string) (string, error) {
	switch name {
	case "mailbox.address":
		return "mail.envelope.rcpt", nil
	case "mailbox.local_part":
		return "mail.route.local_part", nil
	case "mailbox.domain":
		return "mail.route.domain", nil
	case "task.id":
		return "mail.message.ref", nil
	default:
		return "", fmt.Errorf("storage.s3.key_template uses unsupported placeholder {{.%s}}", name)
	}
}

// luaQuote renders s as a Lua 5.4 double-quoted string literal.
func luaQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '\\', '"':
			b.WriteByte('\\')
			b.WriteByte(c)
		case '\n':
			b.WriteString("\\n")
		case '\r':
			b.WriteString("\\r")
		case '\t':
			b.WriteString("\\t")
		default:
			if c < 0x20 || c == 0x7f {
				fmt.Fprintf(&b, "\\%03d", c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}
