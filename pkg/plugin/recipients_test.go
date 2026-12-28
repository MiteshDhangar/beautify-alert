package plugin

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/MiteshDhangar/beautify-alert/pkg/alert"
	"github.com/MiteshDhangar/beautify-alert/pkg/config"
)

// Until an Admin sets allowed domains, alert emails only reach the default
// recipients and saved templates' recipients, whatever ?to= or email_to say.
func TestAlertEmailsOnlyReachKnownRecipientsByDefault(t *testing.T) {
	s := testSettings() // default recipients ops@x.com, no allowed domains
	s.Templates[0].Recipients = "payments-team@x.com"
	for name, tc := range map[string]struct {
		path   string
		label  string
		wantTo string // "" means nothing sent
	}{
		"?to= stranger":             {"/alert?to=victim@outside.test", "", ""},
		"?to= stranger and known":   {"/alert?to=victim@outside.test,ops@x.com", "", "ops@x.com"},
		"email_to stranger":         {"/alert", "victim@outside.test", ""},
		"email_to template address": {"/alert", "payments-team@x.com", "payments-team@x.com"},
		"no override":               {"/alert", "", "ops@x.com"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeSender{}
			a := newTestApp(s, f)
			n := alert.Sample(time.Now())
			if tc.label != "" {
				for i := range n.Alerts {
					n.Alerts[i].Labels["email_to"] = tc.label
				}
			}
			rec := call(t, a, "Editor", http.MethodPost, tc.path, n)
			var sent []string
			for _, m := range f.sent {
				sent = append(sent, m.To...)
			}
			got := strings.Join(sent, ",")
			if got != tc.wantTo {
				t.Errorf("sent to %q, want %q (%d %s)", got, tc.wantTo, rec.status, rec.body)
			}
			if strings.Contains(tc.path+tc.label, "victim") && !strings.Contains(string(rec.body), "not a default or template recipient") {
				t.Errorf("no warning: %s", rec.body)
			}
		})
	}
}

// Once allowed domains are set, they decide instead.
func TestAllowedDomainsReplaceTheKnownRecipientRule(t *testing.T) {
	s := testSettings()
	s.AllowedRecipientDomains = "partner.org"
	f := &fakeSender{}
	a := newTestApp(s, f)
	call(t, a, "Editor", http.MethodPost, "/alert?to=someone@partner.org,victim@outside.test", alert.Sample(time.Now()))
	if len(f.sent) != 1 || strings.Join(f.sent[0].To, ",") != "someone@partner.org" {
		t.Errorf("sent %+v", f.sent)
	}
}

// An editor can resend a test that went to their own address, but a logged
// email to a stranger cannot be resent to them.
func TestResendKeepsTheRecipientRule(t *testing.T) {
	resetLimiter()
	f := &fakeSender{}
	a := newTestApp(testSettings(), f)
	rec := call(t, a, "Editor", http.MethodPost, "/test", previewRequest{Template: config.Template{Name: "x", HTML: "x"}, To: "me@x.com"})
	var e struct{ ID string }
	_ = json.Unmarshal(rec.body, &e)
	if rec := call(t, a, "Editor", http.MethodPost, "/history/"+e.ID+"/resend", nil); rec.status != http.StatusOK || len(f.sent) != 2 {
		t.Fatalf("resend own test: %d %s", rec.status, rec.body)
	}
	// An admin test to a stranger is logged; an editor cannot resend it.
	rec = call(t, a, "Admin", http.MethodPost, "/test", previewRequest{Template: config.Template{Name: "x", HTML: "x"}, To: "stranger@outside.test"})
	_ = json.Unmarshal(rec.body, &e)
	if rec := call(t, a, "Editor", http.MethodPost, "/history/"+e.ID+"/resend", nil); rec.status == http.StatusOK || len(f.sent) != 3 {
		t.Errorf("editor resend to stranger: %d %s, sent %d", rec.status, rec.body, len(f.sent))
	}
}
