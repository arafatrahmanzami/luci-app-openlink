package main

import (
	"strings"
	"testing"
)

func TestParseOpenLinkUCIShowDecodesValues(t *testing.T) {
	data := []byte(`openlink.settings='settings'
openlink.settings.provider_business_name='Provider \'A\' & Co'
openlink.settings.provider_payment_instructions='First line\nSecond line'
unrelated.settings.name='ignored'
`)

	values, err := parseOpenLinkUCIShow(data)
	if err != nil {
		t.Fatalf("parse UCI output: %v", err)
	}
	if got, want := values["provider_business_name"], "Provider 'A' & Co"; got != want {
		t.Fatalf("provider name = %q, want %q", got, want)
	}
	if got, want := values["provider_payment_instructions"], "First line\nSecond line"; got != want {
		t.Fatalf("payment instructions = %q, want %q", got, want)
	}
	if _, exists := values["name"]; exists {
		t.Fatal("unrelated UCI package was parsed")
	}
}

func TestParseOpenLinkUCIShowRejectsMalformedValue(t *testing.T) {
	_, err := parseOpenLinkUCIShow([]byte("openlink.settings.provider_business_name=unquoted\n"))
	if err == nil {
		t.Fatal("unquoted UCI setting was accepted")
	}
}

func TestPortalDisplaySettingsFailClosedForInvalidProviderPass(t *testing.T) {
	base := map[string]string{
		"provider_pass_enabled":          "1",
		"provider_pass_duration":         "5",
		"provider_pass_renewal":          "once",
		"provider_pass_renewal_interval": "1",
		"provider_pass_renewal_unit":     "days",
		"provider_pass_upload_rate":      "128",
		"provider_pass_download_rate":    "256",
	}

	if got := buildPortalDisplaySettings(base).ProviderPassEnabled; !got {
		t.Fatal("valid provider-pass configuration was hidden")
	}

	cases := []struct {
		name  string
		key   string
		value string
	}{
		{"disabled", "provider_pass_enabled", "0"},
		{"empty upload rate", "provider_pass_upload_rate", ""},
		{"empty download rate", "provider_pass_download_rate", ""},
		{"negative upload rate", "provider_pass_upload_rate", "-1"},
		{"negative download rate", "provider_pass_download_rate", "-1"},
		{"missing duration", "provider_pass_duration", ""},
		{"invalid duration", "provider_pass_duration", "0"},
		{"invalid renewal", "provider_pass_renewal", "weekly"},
		{"upload rate too large", "provider_pass_upload_rate", "2147483648"},
		{"download rate too large", "provider_pass_download_rate", "2147483648"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			values := make(map[string]string, len(base))
			for key, value := range base {
				values[key] = value
			}
			values[tc.key] = tc.value
			if got := buildPortalDisplaySettings(values).ProviderPassEnabled; got {
				t.Fatal("invalid provider-pass configuration was shown")
			}
		})
	}
}

func TestPortalDisplaySettingsAllowsUnlimitedProviderPassRates(t *testing.T) {
	values := map[string]string{
		"provider_pass_enabled":          "1",
		"provider_pass_duration":         "5",
		"provider_pass_renewal":          "once",
		"provider_pass_renewal_interval": "1",
		"provider_pass_renewal_unit":     "days",
		"provider_pass_upload_rate":      "0",
		"provider_pass_download_rate":    "0",
	}

	if got := buildPortalDisplaySettings(values).ProviderPassEnabled; !got {
		t.Fatal("zero upload and download rates mean unlimited and must not hide Provider Pass")
	}

	values["provider_pass_upload_rate"] = "128"
	if got := buildPortalDisplaySettings(values).ProviderPassEnabled; !got {
		t.Fatal("zero download rate must remain a valid unlimited setting")
	}
	values["provider_pass_upload_rate"] = "0"
	values["provider_pass_download_rate"] = "256"
	if got := buildPortalDisplaySettings(values).ProviderPassEnabled; !got {
		t.Fatal("zero upload rate must remain a valid unlimited setting")
	}
}

func TestPortalDisplaySettingsUsesHandlerDefaultsForUnsetOptions(t *testing.T) {
	values := map[string]string{
		"provider_pass_enabled": "1",
	}

	settings := buildPortalDisplaySettings(values)
	if !settings.ProviderPassEnabled {
		t.Fatal("unset duration, renewal, and rate caps should use the handler defaults")
	}

	values["provider_pass_duration"] = ""
	if buildPortalDisplaySettings(values).ProviderPassEnabled {
		t.Fatal("explicitly empty duration must fail closed")
	}

	delete(values, "provider_pass_duration")
	values["provider_pass_renewal"] = ""
	if buildPortalDisplaySettings(values).ProviderPassEnabled {
		t.Fatal("explicitly empty renewal policy must fail closed")
	}
}

func TestPortalDisplaySettingsSupportsCustomProviderPassRenewal(t *testing.T) {
	values := map[string]string{
		"provider_pass_enabled":          "1",
		"provider_pass_duration":         "5",
		"provider_pass_renewal":          "interval",
		"provider_pass_renewal_interval": "15",
		"provider_pass_renewal_unit":     "minutes",
		"provider_pass_upload_rate":      "128",
		"provider_pass_download_rate":    "256",
	}
	if !buildPortalDisplaySettings(values).ProviderPassEnabled {
		t.Fatal("valid custom Provider Pass renewal was hidden")
	}

	values["provider_pass_renewal_interval"] = "0"
	if buildPortalDisplaySettings(values).ProviderPassEnabled {
		t.Fatal("zero custom renewal interval must hide Provider Pass")
	}
	values["provider_pass_renewal_interval"] = "15"
	values["provider_pass_renewal_unit"] = "fortnights"
	if buildPortalDisplaySettings(values).ProviderPassEnabled {
		t.Fatal("unsupported custom renewal unit must hide Provider Pass")
	}
}

func TestRenderProviderInfoHTMLEscapesAllProviderValues(t *testing.T) {
	values := map[string]string{
		"provider_info_enabled":         "1",
		"provider_business_name":        `<img src=x onerror="alert(1)"> & Provider`,
		"provider_tagline":              `Business <tagline>`,
		"provider_services":             "Photocopy <script>\nLamination",
		"provider_contact_email":        `owner@example.test`,
		"provider_contact_phone":        `+880 1000 000000`,
		"provider_whatsapp":             `+880 1000 000001`,
		"provider_payment_enabled":      "1",
		"provider_bkash":                `<script>alert(1)</script>`,
		"provider_nagad":                `Nagad <account>`,
		"provider_rocket":               `Rocket & account`,
		"provider_payment_instructions": "Send payment\nThen contact provider",
	}

	got := renderProviderInfoHTML(values)
	for _, want := range []string{
		`&lt;img src=x onerror=&#34;alert(1)&#34;&gt; &amp; Provider`,
		`Business &lt;tagline&gt;`,
		`Photocopy &lt;script&gt;`,
		`&lt;script&gt;alert(1)&lt;/script&gt;`,
		`Nagad &lt;account&gt;`,
		`Rocket &amp; account`,
		"Send payment\nThen contact provider",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered provider information missing escaped value %q: %s", want, got)
		}
	}
	if strings.Contains(got, "<script>") || strings.Contains(got, "<img ") {
		t.Fatalf("unsafe provider HTML was emitted: %s", got)
	}
	for _, want := range []string{
		`data-openlink-copy="1"`,
		`aria-live="polite"`,
		`data-copy-value="Business &lt;tagline&gt;"`,
		`data-copy-value="+880 1000 000000"`,
		`data-copy-value="+880 1000 000001"`,
		`data-copy-value="&lt;script&gt;alert(1)&lt;/script&gt;"`,
		`Copy / কপি`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("provider copy control missing or unsafe: %q", want)
		}
	}
	wantServicesCopy := "data-copy-value=\"Photocopy &lt;script&gt;" + "\n" + "Lamination\""
	if !strings.Contains(got, wantServicesCopy) {
		t.Errorf("multi-line service copy value missing or changed")
	}
}

func TestRenderProviderInfoHonorsVisibilitySwitches(t *testing.T) {
	values := map[string]string{
		"provider_info_enabled":    "0",
		"provider_business_name":   "Hidden business",
		"provider_payment_enabled": "0",
		"provider_bkash":           "Hidden payment",
	}
	if got := renderProviderInfoHTML(values); got != "" {
		t.Fatalf("disabled provider information was rendered: %s", got)
	}

	values["provider_info_enabled"] = "1"
	got := renderProviderInfoHTML(values)
	if !strings.Contains(got, "Hidden business") {
		t.Fatal("enabled contact information was not rendered")
	}
	if strings.Contains(got, "Hidden payment") {
		t.Fatal("disabled payment details were rendered")
	}
}

func TestRenderBusinessServicesEscapesAndBoundsInput(t *testing.T) {
	raw := "Computer typing\n\nPhotocopy <script>alert(1)</script>\nLamination"
	got := renderBusinessServicesHTML(raw)
	if !strings.Contains(got, "Computer typing") ||
		!strings.Contains(got, "Photocopy &lt;script&gt;alert(1)&lt;/script&gt;") ||
		!strings.Contains(got, "Lamination") {
		t.Fatalf("business services were not rendered safely: %s", got)
	}
	if strings.Contains(got, "<script>") {
		t.Fatalf("unescaped HTML found in service list: %s", got)
	}

	lines := make([]string, 30)
	for i := range lines {
		lines[i] = "Service"
	}
	bounded := renderBusinessServicesHTML(strings.Join(lines, "\n"))
	if got := strings.Count(bounded, "<li>"); got != 24 {
		t.Fatalf("rendered %d service items, want maximum of 24", got)
	}
}

func TestBuildPortalDisplaySettingsLoadsBusinessProfile(t *testing.T) {
	values := map[string]string{
		"provider_business_name": "সেবা কেন্দ্র",
		"provider_tagline":       "সব সেবা এক ঠিকানায়",
		"provider_address":       "Bogura",
		"provider_opening_hours": "সকাল ৯টা – রাত ৮টা",
		"provider_services":      "কম্পিউটার কম্পোজ\nফটোকপি\nলেমিনেশন",
	}
	settings := buildPortalDisplaySettings(values)
	if settings.BusinessName != values["provider_business_name"] ||
		settings.BusinessTagline != values["provider_tagline"] ||
		settings.BusinessAddress != values["provider_address"] ||
		settings.BusinessHours != values["provider_opening_hours"] {
		t.Fatalf("business profile fields were not loaded: %#v", settings)
	}
	for _, service := range []string{"কম্পিউটার কম্পোজ", "ফটোকপি", "লেমিনেশন"} {
		if !strings.Contains(settings.BusinessServicesHTML, service) {
			t.Errorf("service %q missing from rendered HTML: %s", service, settings.BusinessServicesHTML)
		}
	}
}

func TestPortalDisplaySettingsExposeDHCPSignalOnlyInRiskHybrid(t *testing.T) {
	values := map[string]string{
		"device_identity_mode":              "risk_hybrid",
		"identity_dhcp_fingerprint_enabled": "1",
	}
	settings := buildPortalDisplaySettings(values)
	if !settings.IdentityDHCPSignalEnabled {
		t.Fatal("DHCP signal should be disclosed when enabled in Risk-based Hybrid")
	}
	values["device_identity_mode"] = "hybrid"
	settings = buildPortalDisplaySettings(values)
	if settings.IdentityDHCPSignalEnabled {
		t.Fatal("DHCP signal should remain inactive outside Risk-based Hybrid")
	}
}
