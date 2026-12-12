package main

import (
	"errors"
	"strings"
	"testing"
)

func TestFreeTrialEnabledFromReaderFailsClosed(t *testing.T) {
	tests := []struct {
		name   string
		value  int64
		err    error
		want   bool
		reader bool
	}{
		{name: "enabled", value: 1, want: true, reader: true},
		{name: "disabled", value: 0, want: false, reader: true},
		{name: "invalid value", value: 2, want: false, reader: true},
		{name: "read failure", err: errors.New("simulated UCI failure"), want: false, reader: true},
		{name: "missing reader", want: false, reader: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var reader func(string, int) (int64, error)
			if tt.reader {
				reader = func(option string, bitSize int) (int64, error) {
					if option != "free_trial_enabled" || bitSize != 32 {
						t.Fatalf("unexpected setting read: option=%q bits=%d", option, bitSize)
					}
					return tt.value, tt.err
				}
			}

			if got := freeTrialEnabledFromReader(reader); got != tt.want {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRenderPortalThemeFreeTrialVisibility(t *testing.T) {
	template := []byte(`<html><body>{{BRAND}}<div id="freeTrialSection" style="{{FREE_TRIAL_DISPLAY}}margin-top:16px;"></div></body></html>`)

	tests := []struct {
		name       string
		enabled    bool
		visibility string
	}{
		{name: "enabled", enabled: true, visibility: `id="freeTrialSection" style="margin-top:16px;`},
		{name: "disabled", enabled: false, visibility: `id="freeTrialSection" style="display:none;margin-top:16px;`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderPortalTheme(template, `Test <Portal>`, tt.enabled)
			if !strings.Contains(got, tt.visibility) {
				t.Fatalf("rendered page missing expected visibility %q: %s", tt.visibility, got)
			}
			if !strings.Contains(got, "Test &lt;Portal&gt;") {
				t.Fatal("brand was not HTML-escaped")
			}
			if strings.Contains(got, "{{FREE_TRIAL_DISPLAY}}") {
				t.Fatal("free-trial visibility marker remains in rendered page")
			}
		})
	}
}

func TestRenderPortalThemePaymentVisibilityDefaultsToHidden(t *testing.T) {
	template := []byte(`<a href="/payment" style="{{PAYMENT_DISPLAY}}">Buy access</a>`)

	disabled := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{})
	if !strings.Contains(disabled, `style="display:none;"`) {
		t.Fatalf("payment link was not hidden by default: %s", disabled)
	}
	if strings.Contains(disabled, "{{PAYMENT_DISPLAY}}") {
		t.Fatal("payment visibility marker remains in disabled page")
	}

	enabled := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{PaymentEnabled: true})
	if !strings.Contains(enabled, `style="">`) {
		t.Fatalf("enabled payment link was not shown: %s", enabled)
	}
}

func TestRenderPortalThemeLoadsCopyHelperOnlyWhenProviderDetailsExist(t *testing.T) {
	template := []byte("<html><body>{{PROVIDER_INFO}}</body></html>")

	withDetails := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		ProviderInfoHTML: "<section id=\"providerInfo\">Public provider details</section>",
	})
	if !strings.Contains(withDetails, `src="/provider-copy.js" defer`) {
		t.Fatalf("provider copy helper was not loaded: %s", withDetails)
	}
	if got := strings.Count(withDetails, "provider-copy.js"); got != 1 {
		t.Fatalf("copy helper included %d times, want 1", got)
	}

	withoutDetails := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{})
	if strings.Contains(withoutDetails, "provider-copy.js") {
		t.Fatalf("copy helper should not load when provider details are hidden: %s", withoutDetails)
	}
}

func TestRenderPortalThemeEscapesBusinessProfile(t *testing.T) {
	template := []byte("{{BUSINESS_NAME}}|{{BUSINESS_TAGLINE}}|{{BUSINESS_ADDRESS}}|{{BUSINESS_HOURS}}|{{BUSINESS_SERVICES}}")
	settings := portalDisplaySettings{
		BusinessName:         "<Shop>",
		BusinessTagline:      "Best <service>",
		BusinessAddress:      "Street & Road",
		BusinessHours:        "9-5",
		BusinessServicesHTML: renderBusinessServicesHTML("Photocopy <script>"),
	}
	got := renderPortalThemeWithSettings(template, "Fallback", settings)
	for _, want := range []string{
		"&lt;Shop&gt;",
		"Best &lt;service&gt;",
		"Street &amp; Road",
		"9-5",
		"Photocopy &lt;script&gt;",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered business page missing escaped value %q: %s", want, got)
		}
	}
	if strings.Contains(got, "<script>") {
		t.Fatalf("untrusted service markup was emitted: %s", got)
	}
}

func TestSupportedPortalThemeAllowlist(t *testing.T) {
	for _, theme := range []string{
		"default",
		"modern",
		"corporate",
		"music",
		"bangla-business",
	} {
		if !isSupportedPortalTheme(theme) {
			t.Errorf("theme %q should be supported", theme)
		}
	}

	for _, theme := range []string{"", "../default", "unknown"} {
		if isSupportedPortalTheme(theme) {
			t.Errorf("theme %q should be rejected", theme)
		}
	}
}

func TestIdentityPortalReadsFASBootstrapAtRequestTime(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentitySMSOTPEnabled: true,
		IdentityGoogleEnabled: true,
	})
	postAt := strings.Index(got, "async function post(path, body)")
	fasAt := strings.Index(got, "var fas = window.OPENLINK_FAS_SESSION || \"\"")
	bootstrapLiteral := "var fas = window.OPENLINK_FAS_SESSION || \"\";"
	if postAt < 0 || fasAt < postAt || !strings.Contains(got, bootstrapLiteral) {
		t.Fatalf("identity script must read the FAS handle inside each request, not at initial script evaluation: %s", got)
	}
}

func TestIdentityOAuthPopupOpensBeforeBrokerRequest(t *testing.T) {
	got := renderPortalThemeWithSettings([]byte(`<html><body><form id="voucherForm"></form></body></html>`), "OpenLink",
		portalDisplaySettings{IdentityGoogleEnabled: true})
	start := strings.Index(got, "async function startOAuth(factor)")
	if start < 0 {
		t.Fatal("OAuth start function is missing")
	}
	end := strings.Index(got[start:], "  var smsSend")
	if end < 0 {
		t.Fatal("OAuth start function is incomplete")
	}
	function := got[start : start+end]
	openAt := strings.Index(function, "window.open(")
	awaitAt := strings.Index(function, "await post(\"/identity/start\"")
	if openAt < 0 || awaitAt < 0 || openAt > awaitAt {
		t.Fatalf("OAuth popup must open during the user click before awaiting the broker: %s", function)
	}
}

func TestDHCPOnlyIdentityPanelRequiresGuestConsent(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentityDHCPSignalEnabled: true,
		IdentityRiskHybridEnabled: true,
	})
	for _, want := range []string{
		"openlinkIdentityBrowserConsent",
		"I voluntarily consent to collecting limited DHCP client categories",
		"temporary memory until you consent",
		"Share optional signals",
		"openlinkIdentitySignalRevoke",
		"Withdraw optional signal consent and delete saved weak signals",
		"Saved browser/DHCP weak signals for this device were deleted.",
		"var browserSignalEnabled = false;",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("DHCP-only consent panel missing %q: %s", want, got)
		}
	}
}

func TestIdentityProviderVerificationRequiresSeparateGuestConsent(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentitySMSOTPEnabled:   true,
		IdentityGoogleEnabled:   true,
		IdentityFacebookEnabled: true,
	})
	for _, want := range []string{
		"openlinkIdentityProviderConsent",
		"I voluntarily consent to sending my phone number",
		"providerConsentAllowed()",
		"if (!providerConsentAllowed()) return;",
		"provider_consent: true",
		"not my email or profile details",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("provider consent UI/script missing %q", want)
		}
	}
	weakOnly := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentityDHCPSignalEnabled: true,
		IdentityRiskHybridEnabled: true,
	})
	if strings.Contains(weakOnly, `<input id="openlinkIdentityProviderConsent"`) {
		t.Fatal("weak-signal consent must not render or imply phone/account-provider consent")
	}
}

func TestWeakSignalPrivacyWithdrawalControlHasOneUniqueID(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentityBrowserSignalEnabled: true,
		IdentityDHCPSignalEnabled:    true,
		IdentityRiskHybridEnabled:    true,
	})
	if count := strings.Count(got, `id="openlinkIdentitySignalRevoke"`); count != 1 {
		t.Fatalf("privacy withdrawal control rendered %d times, want one unique control", count)
	}
	if count := strings.Count(got, `getElementById("openlinkIdentitySignalRevoke")`); count != 1 {
		t.Fatalf("privacy withdrawal handler lookup rendered %d times, want one", count)
	}
}

func TestPrivacyWithdrawalControlRemainsAvailableWhenNoFactorsAreEnabled(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{})
	for _, want := range []string{
		"Privacy choices and additional verification",
		"No optional identity collection is currently enabled",
		"openlinkIdentitySignalRevoke",
		"Withdraw optional signal consent and delete saved weak signals",
		"post(\"/identity/browser-signal\", { revoke: true })",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("privacy withdrawal control missing %q", want)
		}
	}
}

func TestWeakSignalWithdrawalRemainsVisibleOutsideRiskHybridMode(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentityBrowserSignalEnabled: true,
		IdentityDHCPSignalEnabled:    true,
		IdentityRiskHybridEnabled:    false,
	})
	for _, want := range []string{
		"Optional weak-signal collection is currently disabled",
		"openlinkIdentitySignalRevoke",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("withdrawal control unavailable outside Risk-based Hybrid: missing %q", want)
		}
	}
	if strings.Contains(got, "Share optional signals") {
		t.Fatal("weak-signal collection button must be hidden outside Risk-based Hybrid mode")
	}
}

func TestPortalExplainsMandatoryFactorModeMismatch(t *testing.T) {
	template := []byte(`<html><body><form id="voucherForm"></form></body></html>`)
	got := renderPortalThemeWithSettings(template, "OpenLink", portalDisplaySettings{
		IdentityMandatoryFactorMisconfigured: true,
	})
	for _, want := range []string{
		"role=\"alert\"",
		"required phone/account verification configured",
		"Sign-in is blocked",
		"administrator restores Risk-based Hybrid",
		"openlinkIdentitySignalRevoke",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("mode-mismatch warning missing %q", want)
		}
	}
	if strings.Contains(got, "Continue with Google") || strings.Contains(got, "Send verification code") {
		t.Fatal("unusable provider controls must not be shown while identity policy is misconfigured")
	}
}
