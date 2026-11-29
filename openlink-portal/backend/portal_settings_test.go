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
		{"zero upload", "provider_pass_upload_rate", "0"},
		{"zero download", "provider_pass_download_rate", "0"},
		{"missing duration", "provider_pass_duration", ""},
		{"invalid duration", "provider_pass_duration", "0"},
		{"invalid renewal", "provider_pass_renewal", "weekly"},
		{"rate too large", "provider_pass_upload_rate", "2147483648"},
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

func TestPortalDisplaySettingsUsesHandlerDefaultsForUnsetOptions(t *testing.T) {
	values := map[string]string{
		"provider_pass_enabled":       "1",
		"provider_pass_upload_rate":   "128",
		"provider_pass_download_rate": "256",
	}

	settings := buildPortalDisplaySettings(values)
	if !settings.ProviderPassEnabled {
		t.Fatal("unset duration and renewal should use the handler defaults of 5 minutes and once")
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
