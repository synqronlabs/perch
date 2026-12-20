// Package provision creates the Corbie domain, listeners, credentials,
// routing script, and inbound route needed by a perch installation.
package provision

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/synqronlabs/corbie-go/v2/admin"
	"github.com/synqronlabs/corbie-go/v2/admin/api"
	"github.com/synqronlabs/perch/internal/config"
)

// Record is one DNS instruction returned by Corbie.
type Record struct {
	Name     string
	Type     string
	Value    string
	Priority int32
	Purpose  string
}

// Options controls provisioning.
type Options struct {
	BaseURL                  string
	Token                    string
	TokenSource              func(ctx context.Context, operation string) (string, error)
	Tenant                   string
	Hostname                 string
	DataDir                  string
	Domain                   string
	InboundDomain            string
	SendingDomain            string
	EnableSubmission         bool
	Storage                  config.StorageConfig
	DryRun                   bool
	AuthPolicy               string
	Rspamd                   bool
	RejectMalware            bool
	RejectHighConfidenceSpam bool
	RateLimit                *RateLimit
}

// RateLimit configures an MTA listener override. Zero fields are left at zero
// in the request; callers normally set all fields.
type RateLimit struct {
	MessageRatePerMinute   float64
	RecipientRatePerMinute float64
	TaskRatePerMinute      float64
	Burst                  int32
	MaxConcurrency         int32
}

// Result is the generated configuration and the DNS records the user must
// publish.
type Result struct {
	Config   config.Config
	DNS      []Record
	Notes    []string
	DomainID uuid.UUID
	RouteID  uuid.UUID
}

// Run creates or reuses the Corbie resources. It never stores the
// control-plane token.
func Run(ctx context.Context, opts Options) (*Result, error) {
	if strings.TrimSpace(opts.Tenant) == "" {
		return nil, errors.New("provision: workspace slug is required")
	}
	if strings.TrimSpace(opts.Domain) == "" {
		return nil, errors.New("provision: mail domain is required")
	}
	inboundDomain := opts.InboundDomain
	if strings.TrimSpace(inboundDomain) == "" {
		inboundDomain = opts.Domain
	}
	sendingDomain := opts.SendingDomain
	if strings.TrimSpace(sendingDomain) == "" {
		sendingDomain = opts.Domain
	}
	cfg := config.Default()
	if opts.Storage.Mode == "" {
		opts.Storage.Mode = config.StorageSQLite
	}
	if opts.Storage.Mode == config.StorageS3 && opts.Storage.S3.KeyTemplate == "" {
		opts.Storage.S3.KeyTemplate = "perch/{{.mailbox.address}}/{{.task.id}}.eml"
	}
	if opts.Storage.Mode == config.StorageS3 && opts.Storage.S3.SpoolMaxBytes == 0 {
		opts.Storage.S3.SpoolMaxBytes = 256 << 20
	}
	cfg.DataDir = opts.DataDir
	cfg.Hostname = opts.Hostname
	cfg.Storage = opts.Storage
	cfg.Setup.Domain = opts.Domain
	cfg.Setup.InboundDomain = inboundDomain
	cfg.Setup.SendingDomain = sendingDomain
	result := &Result{Config: cfg}

	if opts.DryRun {
		result.Notes = []string{
			"would create or reuse sending domain " + sendingDomain,
			"would create MTA listener, publish its routing script, and create inbound route for " + inboundDomain,
			"would enable client notifications and mint an MTA listener credential",
		}
		if opts.EnableSubmission {
			result.Notes = append(result.Notes, "would create submission listener, sending-domain policy, and listener credential")
		}
		if opts.Storage.Mode == config.StorageS3 {
			result.Notes = append(result.Notes, "would create S3 integration and archive inbound mail through the routing script")
		}
		return result, nil
	}

	if strings.TrimSpace(opts.Token) == "" && opts.TokenSource == nil {
		return nil, errors.New("provision: control-plane token is required")
	}
	adminOpts := []admin.Option{}
	if opts.TokenSource != nil {
		adminOpts = append(adminOpts, admin.WithTokenSource(opts.TokenSource))
	} else {
		adminOpts = append(adminOpts, admin.WithToken(opts.Token))
	}
	if strings.TrimSpace(opts.BaseURL) != "" {
		adminOpts = append(adminOpts, admin.WithBaseURL(opts.BaseURL))
	}
	client, err := admin.New(adminOpts...)
	if err != nil {
		return nil, fmt.Errorf("create Corbie admin client: %w", err)
	}
	ws := client.Workspace(opts.Tenant)
	if _, err := ws.Tenant.Get(ctx); err != nil {
		return nil, fmt.Errorf("validate workspace %q: %w", opts.Tenant, err)
	}

	sending, err := ensureDomain(ctx, ws, sendingDomain)
	if err != nil {
		return nil, err
	}
	result.DomainID = sending.ID
	result.DNS = append(result.DNS, records(sending.RequiredCustomerRecords)...)

	mta, err := ensureMTA(ctx, ws)
	if err != nil {
		return nil, err
	}
	result.Config.Setup.MTAListenerID = mta.ID.String()
	if _, err := ws.Listeners.SetRspamdScanning(ctx, mta.ID, opts.Rspamd); err != nil {
		return nil, fmt.Errorf("configure Rspamd scanning: %w", err)
	}
	if opts.RateLimit != nil {
		if _, err := ws.MTARateLimits.PutListenerOverride(ctx, mta.ID, api.MTARateLimitPolicy{
			MessageRatePerMinute:   opts.RateLimit.MessageRatePerMinute,
			RecipientRatePerMinute: opts.RateLimit.RecipientRatePerMinute,
			TaskRatePerMinute:      opts.RateLimit.TaskRatePerMinute,
			Burst:                  opts.RateLimit.Burst,
			MaxConcurrency:         opts.RateLimit.MaxConcurrency,
		}); err != nil {
			return nil, fmt.Errorf("configure MTA rate limit: %w", err)
		}
	}

	storageRefName := ""
	if opts.Storage.Mode == config.StorageS3 {
		storageRefName = storageRef(opts.Storage.S3, inboundDomain)
		if err := ensureStorage(ctx, ws, storageRefName, opts.Storage.S3); err != nil {
			return nil, err
		}
		result.Config.Setup.StorageRef = storageRefName
	}
	source, err := mtaScript(opts, storageRefName)
	if err != nil {
		return nil, err
	}
	if err := ensureRoutingScript(ctx, ws, mta.ID, source); err != nil {
		return nil, err
	}

	notification, err := ws.Listeners.SetNotifications(ctx, mta.ID, true)
	if err != nil {
		return nil, fmt.Errorf("enable MTA notifications: %w", err)
	}
	mtaKey, err := ws.ListenerCredentials.CreateCredential(ctx, mta.ID)
	if err != nil {
		return nil, fmt.Errorf("create MTA listener credential: %w", err)
	}
	result.Config.Corbie.Listeners = append(result.Config.Corbie.Listeners, config.ListenerConfig{
		ID: mta.ID.String(), Kind: "mta", Username: mtaKey.Username,
		SecretValue: mtaKey.Secret, Consumer: notification.Consumer,
	})

	route, err := ensureInboundRoute(ctx, ws, mta.ID, inboundDomain)
	if err != nil {
		return nil, err
	}
	result.RouteID = route.ID
	result.DNS = append(result.DNS, records(route.RequiredCustomerRecords)...)

	if opts.EnableSubmission {
		submission, err := ensureSubmission(ctx, ws)
		if err != nil {
			return nil, err
		}
		result.Config.Setup.SubListenerID = submission.ID.String()
		subNotification, err := ws.Listeners.SetNotifications(ctx, submission.ID, true)
		if err != nil {
			return nil, fmt.Errorf("enable submission notifications: %w", err)
		}
		if _, err := ws.SendingDomainPolicies.Replace(ctx, submission.ID, api.ReplaceSendingDomainPolicyRequest{
			Grants: []api.SendingDomainPolicyGrantRequest{{DomainID: sending.ID}},
		}); err != nil {
			return nil, fmt.Errorf("authorize sending domain on submission listener: %w", err)
		}
		subKey, err := ws.ListenerCredentials.CreateCredential(ctx, submission.ID)
		if err != nil {
			return nil, fmt.Errorf("create submission listener credential: %w", err)
		}
		result.Config.Corbie.Listeners = append(result.Config.Corbie.Listeners, config.ListenerConfig{
			ID: submission.ID.String(), Kind: "submission",
			Username: subKey.Username, SecretValue: subKey.Secret, Consumer: subNotification.Consumer,
		})
	}

	result.Config.Corbie.SubmissionHost = "smtp.corbie.mx"
	result.Config.Corbie.SubmissionPort = 587
	result.Config.Corbie.NotificationURL = "wss://nats.corbie.sh"
	result.Config.Corbie.FeedbackURL = "https://api.corbie.sh"
	result.DNS = dedupeRecords(result.DNS)
	return result, nil
}

func ensureDomain(ctx context.Context, ws *admin.Workspace, name string) (*admin.Domain, error) {
	for domain, err := range ws.Domains.List(ctx, admin.ListDomainsOptions{}) {
		if err != nil {
			return nil, fmt.Errorf("list domains: %w", err)
		}
		if strings.EqualFold(domain.DomainName, name) {
			if domain.SendingEnabled {
				return &domain, nil
			}
			var dmarc *string
			if address, ok := domain.DmarcReportAddress.Get(); ok && address != "" {
				dmarc = &address
			}
			enabled, err := ws.Domains.Replace(ctx, domain.ID, admin.ReplaceDomainInput{
				DMARCReportAddress: dmarc, SendingEnabled: true,
			})
			if err != nil {
				return nil, fmt.Errorf("enable sending on domain %q: %w", name, err)
			}
			return enabled, nil
		}
	}
	domain, err := ws.Domains.Create(ctx, admin.CreateDomainInput{DomainName: name})
	if err != nil {
		return nil, fmt.Errorf("create sending domain %q: %w", name, err)
	}
	return domain, nil
}

func ensureMTA(ctx context.Context, ws *admin.Workspace) (*admin.Listener, error) {
	for listener, err := range ws.Listeners.List(ctx, admin.ListListenersOptions{ListenerType: admin.ListenerTypeMta}) {
		if err != nil {
			return nil, fmt.Errorf("list MTA listeners: %w", err)
		}
		if strings.EqualFold(listener.DisplayName, "perch inbound") {
			return &listener, nil
		}
	}
	listener, err := ws.Listeners.Create(ctx, admin.CreateListenerInput{
		DisplayName: "perch inbound", ListenerType: admin.ListenerTypeMta,
		StreamType: admin.CreatableListenerStreamTypeTransactional,
	})
	if err != nil {
		return nil, fmt.Errorf("create MTA listener: %w", err)
	}
	return listener, nil
}

func ensureSubmission(ctx context.Context, ws *admin.Workspace) (*admin.Listener, error) {
	for listener, err := range ws.Listeners.List(ctx, admin.ListListenersOptions{ListenerType: admin.ListenerTypeSubmission}) {
		if err != nil {
			return nil, fmt.Errorf("list submission listeners: %w", err)
		}
		if strings.EqualFold(listener.DisplayName, "perch submission") {
			return &listener, nil
		}
	}
	listener, err := ws.Listeners.Create(ctx, admin.CreateListenerInput{
		DisplayName: "perch submission", ListenerType: admin.ListenerTypeSubmission,
		StreamType: admin.CreatableListenerStreamTypeTransactional,
	})
	if err != nil {
		return nil, fmt.Errorf("create submission listener: %w", err)
	}
	return listener, nil
}

func ensureInboundRoute(ctx context.Context, ws *admin.Workspace, listenerID uuid.UUID, domain string) (*admin.InboundRoute, error) {
	for route, err := range ws.InboundRoutes.List(ctx, admin.ListInboundRoutesOptions{}) {
		if err != nil {
			return nil, fmt.Errorf("list inbound routes: %w", err)
		}
		if strings.EqualFold(route.DomainName, domain) {
			return &route, nil
		}
	}
	route, err := ws.InboundRoutes.Create(ctx, api.CreateInboundRouteRequest{
		MtaListenerID: listenerID, DomainName: domain,
		OnboardDomainIfMissing: api.NewOptBool(true),
	})
	if err != nil {
		return nil, fmt.Errorf("create inbound route %q: %w", domain, err)
	}
	return route, nil
}

func ensureStorage(ctx context.Context, ws *admin.Workspace, ref string, cfg config.S3Config) error {
	update := api.UpdateStorageIntegrationRequest{
		DisplayName: "perch archive",
		AccessKey:   cfg.AccessKey, SecretKey: cfg.Secret(), BucketName: cfg.Bucket,
		Region: cfg.Region, EndpointURL: cfg.Endpoint, ForcePathStyle: cfg.ForcePathStyle,
	}
	if existing, err := ws.StorageIntegrations.GetByRef(ctx, ref); err == nil {
		if _, err := ws.StorageIntegrations.Update(ctx, existing.ID, update); err != nil {
			return fmt.Errorf("update S3 storage integration: %w", err)
		}
		if !existing.IsActive {
			if _, err := ws.StorageIntegrations.SetActive(ctx, existing.ID, api.SetIntegrationActiveRequest{IsActive: true}); err != nil {
				return fmt.Errorf("activate S3 storage integration: %w", err)
			}
		}
		return nil
	} else if !admin.IsCode(err, "storage_integration_not_found") && !admin.IsCode(err, "not_found") {
		return fmt.Errorf("look up S3 storage integration: %w", err)
	}
	_, err := ws.StorageIntegrations.Create(ctx, api.CreateStorageIntegrationRequest{
		StorageRef: ref, DisplayName: update.DisplayName,
		AccessKey: update.AccessKey, SecretKey: update.SecretKey, BucketName: update.BucketName,
		Region: update.Region, EndpointURL: update.EndpointURL, ForcePathStyle: update.ForcePathStyle,
	})
	if err != nil {
		return fmt.Errorf("create S3 storage integration: %w", err)
	}
	return nil
}

// ensureRoutingScript creates and publishes a revision when the listener is not
// already running the desired source.
func ensureRoutingScript(ctx context.Context, ws *admin.Workspace, listenerID uuid.UUID, source string) error {
	current, err := ws.RoutingScripts.Get(ctx, listenerID)
	if err != nil {
		return fmt.Errorf("read MTA routing script: %w", err)
	}
	if current.Published.Set && current.Published.Value.Source == source {
		return nil
	}
	draft, err := ws.RoutingScripts.CreateRevision(ctx, listenerID, source)
	if err != nil {
		return fmt.Errorf("save MTA routing script: %w", err)
	}
	if !draft.Publishable {
		return fmt.Errorf("MTA routing script is not publishable: %s", diagnosticsText(draft.Diagnostics))
	}
	if _, err := ws.RoutingScripts.PublishRevision(ctx, listenerID, draft.Revision); err != nil {
		return fmt.Errorf("publish MTA routing script: %w", err)
	}
	return nil
}

func diagnosticsText(diagnostics []api.ScriptDiagnostic) string {
	if len(diagnostics) == 0 {
		return "validation failed"
	}
	parts := make([]string, 0, len(diagnostics))
	for _, diagnostic := range diagnostics {
		location := fmt.Sprintf("line %d", diagnostic.Line)
		if diagnostic.Column > 0 {
			location = fmt.Sprintf("%s:%d", location, diagnostic.Column)
		}
		parts = append(parts, fmt.Sprintf("%s: %s", location, diagnostic.Message))
	}
	return strings.Join(parts, "; ")
}

func records(in []api.DNSInstructionRecord) []Record {
	out := make([]Record, 0, len(in))
	for _, record := range in {
		item := Record{Name: record.Name, Type: string(record.Type), Value: record.Value}
		if record.Priority.Set {
			item.Priority = record.Priority.Value
		}
		if record.Purpose.Set {
			item.Purpose = record.Purpose.Value
		}
		out = append(out, item)
	}
	return out
}

func dedupeRecords(in []Record) []Record {
	seen := make(map[string]struct{}, len(in))
	out := in[:0]
	for _, record := range in {
		key := record.Type + "|" + record.Name + "|" + record.Value
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, record)
	}
	return out
}

func storageRef(_ config.S3Config, domain string) string {
	return "perch-" + strings.ReplaceAll(domain, ".", "-")
}

// DNSWaitOptions controls Corbie DNS verification polling.
type DNSWaitOptions struct {
	BaseURL     string
	Token       string
	TokenSource func(ctx context.Context, operation string) (string, error)
	Tenant      string
	Result      *Result
	Interval    time.Duration
	Timeout     time.Duration
	Logf        func(string, ...any)
}

// WaitForDNS polls Corbie until the sending domain and inbound route are
// verified, or the timeout expires.
func WaitForDNS(ctx context.Context, opts DNSWaitOptions) error {
	result := opts.Result
	if result == nil || result.DomainID == uuid.Nil {
		return errors.New("provision: result has no domain to verify")
	}
	if strings.TrimSpace(opts.Tenant) == "" {
		return errors.New("provision: workspace slug is required")
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = 15 * time.Second
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	adminOpts := []admin.Option{}
	if opts.TokenSource != nil {
		adminOpts = append(adminOpts, admin.WithTokenSource(opts.TokenSource))
	} else {
		if strings.TrimSpace(opts.Token) == "" {
			return errors.New("provision: control-plane token is required")
		}
		adminOpts = append(adminOpts, admin.WithToken(opts.Token))
	}
	if strings.TrimSpace(opts.BaseURL) != "" {
		adminOpts = append(adminOpts, admin.WithBaseURL(opts.BaseURL))
	}
	client, err := admin.New(adminOpts...)
	if err != nil {
		return fmt.Errorf("create Corbie admin client: %w", err)
	}
	ws := client.Workspace(opts.Tenant)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		domain, err := ws.Domains.Get(ctx, result.DomainID)
		if err != nil {
			return fmt.Errorf("check sending domain: %w", err)
		}
		domainOK := domain.Status == admin.DomainStatusVerified
		routeOK := result.RouteID == uuid.Nil
		if !routeOK {
			route, err := ws.InboundRoutes.Get(ctx, result.RouteID)
			if err != nil {
				return fmt.Errorf("check inbound route: %w", err)
			}
			routeOK = route.IsVerified
			if route.VerificationStatus == admin.InboundRouteVerificationStatusSuspended {
				return errors.New("inbound route is suspended")
			}
		}
		if domain.Status == admin.DomainStatusSuspended {
			return errors.New("sending domain is suspended")
		}
		if domainOK && routeOK {
			logf("Corbie DNS verification complete")
			return nil
		}
		logf("waiting for Corbie DNS verification (domain=%s route=%t)", domain.Status, routeOK)
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for DNS verification: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}
