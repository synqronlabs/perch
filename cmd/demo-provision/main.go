// Command demo-provision configures the Corbie submission listener used by the
// perch live demo. It publishes a routing script that allows mail only to the
// demo domain and delivers it through the shared pool.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/synqronlabs/corbie-go/v2/admin"
	"github.com/synqronlabs/perch/internal/corbieauth"
)

func main() {
	workspace := flag.String("workspace", "kush", "Corbie workspace slug")
	listenerID := flag.String("listener", "", "submission listener ID")
	domain := flag.String("domain", "tryperch.corbie.sh", "demo domain")
	flag.Parse()
	if *listenerID == "" {
		fatal("--listener is required")
	}
	id, err := uuid.Parse(*listenerID)
	if err != nil {
		fatal("parse listener: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	authCfg := corbieauth.Config{
		Issuer:       corbieauth.DefaultIssuer,
		DashboardURL: corbieauth.DefaultDashboardURL,
		ClientID:     corbieauth.DefaultClientID,
	}
	auth, err := corbieauth.Start(ctx, authCfg)
	if err != nil {
		fatal("start device authorization: %v", err)
	}
	fmt.Println("Approve perch in your browser:")
	fmt.Printf("  %s\n\n", auth.ConsentURL(authCfg.DashboardURL))
	fmt.Printf("Code: %s\n\n", auth.UserCode)
	fmt.Println("Waiting for approval...")
	token, err := corbieauth.Wait(ctx, authCfg, auth)
	if err != nil {
		fatal("authorize: %v", err)
	}

	client, err := admin.New(admin.WithToken(token.AccessToken))
	if err != nil {
		fatal("create admin client: %v", err)
	}
	source := demoScript(*domain)
	draft, err := client.Workspace(*workspace).RoutingScripts.CreateRevision(ctx, id, source)
	if err != nil {
		fatal("save submission routing script: %v", err)
	}
	if !draft.Publishable {
		for _, diagnostic := range draft.Diagnostics {
			fmt.Fprintf(os.Stderr, "diagnostic line %d:%d: %s\n", diagnostic.Line, diagnostic.Column, diagnostic.Message)
		}
		fatal("submission routing script is not publishable")
	}
	if _, err := client.Workspace(*workspace).RoutingScripts.PublishRevision(ctx, id, draft.Revision); err != nil {
		fatal("publish submission routing script: %v", err)
	}
	fmt.Printf("published submission listener routing script revision %d\n", draft.Revision)
}

func demoScript(domain string) string {
	suffix := "@" + strings.ToLower(strings.TrimSpace(domain))
	rejectText := "The perch live demo only accepts " + suffix + " recipients"
	return `local deps = {}

function handle(mail, corbie)
  local suffix = ` + strconv.Quote(suffix) + `
  if #mail.envelope.rcpt_to > 5 then
    return corbie.reject{
      code = 550,
      enhanced = "5.7.1",
      text = ` + strconv.Quote("The perch live demo accepts at most 5 recipients per message") + `,
      reason = "perch_demo_recipient_limit",
    }
  end
  for _, rcpt in ipairs(mail.envelope.rcpt_to) do
    local normalized = string.lower(rcpt)
    if #normalized < #suffix or normalized:sub(-#suffix) ~= suffix then
      return corbie.reject{
        code = 550,
        enhanced = "5.7.1",
        text = ` + strconv.Quote(rejectText) + `,
        reason = "perch_demo_external_recipient_blocked",
      }
    end
  end
  return corbie.deliver:shared()
end
`
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "demo-provision: "+format+"\n", args...)
	os.Exit(1)
}
