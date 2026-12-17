package main

import (
	"bufio"
	"errors"
	"fmt"
	"html"
	"os/exec"
	"strconv"
	"strings"
)

type portalDisplaySettings struct {
	FreeTrialEnabled                     bool
	PaymentEnabled                       bool
	ManualPaymentEnabled                 bool
	ProviderPassEnabled                  bool
	IdentitySMSOTPEnabled                bool
	IdentityGoogleEnabled                bool
	IdentityFacebookEnabled              bool
	IdentityBrowserSignalEnabled         bool
	IdentityDHCPSignalEnabled            bool
	IdentityRiskHybridEnabled            bool
	IdentityMandatoryFactorMisconfigured bool
	ProviderInfoHTML                     string
	BusinessName                         string
	BusinessTagline                      string
	BusinessAddress                      string
	BusinessHours                        string
	BusinessServicesHTML                 string
}

// decodeUCIShowValue decodes the single-quoted values emitted by "uci show".
// It supports escaped quotes, backslashes, and common control characters.
func decodeUCIShowValue(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '\'' || raw[len(raw)-1] != '\'' {
		return "", errors.New("UCI show value is not single-quoted")
	}

	var decoded strings.Builder
	for i := 1; i < len(raw)-1; i++ {
		ch := raw[i]
		if ch == '\'' {
			return "", errors.New("unescaped quote in UCI show value")
		}
		if ch != '\\' {
			decoded.WriteByte(ch)
			continue
		}

		i++
		if i >= len(raw)-1 {
			return "", errors.New("trailing escape in UCI show value")
		}
		switch raw[i] {
		case 'n':
			decoded.WriteByte('\n')
		case 'r':
			decoded.WriteByte('\r')
		case 't':
			decoded.WriteByte('\t')
		default:
			decoded.WriteByte(raw[i])
		}
	}
	return decoded.String(), nil
}

// parseOpenLinkUCIShow parses only options in the named settings section.
// Other sections and package output are ignored.
func parseOpenLinkUCIShow(data []byte) (map[string]string, error) {
	const prefix = "openlink.settings."
	values := make(map[string]string)

	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 4096), 1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		key, raw, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if !strings.HasPrefix(key, prefix) {
			continue
		}

		option := strings.TrimPrefix(key, prefix)
		if option == "" || strings.ContainsAny(option, ". \t\r\n") {
			return nil, errors.New("invalid OpenLink UCI option name")
		}

		value, err := decodeUCIShowValue(raw)
		if err != nil {
			return nil, fmt.Errorf("decode OpenLink setting %s: %w", option, err)
		}
		values[option] = value
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return values, nil
}

func validPositivePortalInteger(value string, maximum int64) bool {
	number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	return err == nil && number > 0 && number <= maximum
}

// Rate caps use zero to mean unlimited; duration values must remain positive.
func validNonNegativePortalInteger(value string, maximum int64) bool {
	number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32)
	return err == nil && number >= 0 && number <= maximum
}

func renderProviderCopyRow(label, value string, multiline bool) string {
	safeLabel := html.EscapeString(label)
	safeValue := html.EscapeString(value)

	valueStyle := "min-width:0;flex:1 1 180px;overflow-wrap:anywhere;"
	if multiline {
		valueStyle += "white-space:pre-wrap;"
	}

	return "<div class=\"openlink-copy-row\" style=\"display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin:6px 0;\">" +
		"<div style=\"" + valueStyle + "\"><strong>" + safeLabel + ":</strong> " + safeValue + "</div>" +
		"<button type=\"button\" data-openlink-copy=\"1\" data-copy-value=\"" + safeValue +
		"\" aria-label=\"Copy " + safeLabel +
		"\" style=\"flex:0 0 auto;padding:6px 12px;border:1px solid #9aa4b2;border-radius:8px;background:#f4f6f8;color:#17212f;font:inherit;font-size:.9rem;font-weight:650;cursor:pointer;\">Copy / কপি</button>" +
		"<span data-openlink-copy-status role=\"status\" aria-live=\"polite\" style=\"min-width:1px;font-size:.85rem;color:#18794e;\"></span>" +
		"</div>"
}

func renderProviderInfoHTML(values map[string]string) string {
	var sections []string

	if values["provider_info_enabled"] == "1" {
		var rows []string
		fields := []struct {
			key   string
			label string
		}{
			{"provider_business_name", "Provider"},
			{"provider_tagline", "Business tagline"},
			{"provider_contact_email", "Email"},
			{"provider_contact_phone", "Phone"},
			{"provider_whatsapp", "WhatsApp"},
			{"provider_address", "Address"},
			{"provider_opening_hours", "Opening hours"},
		}
		for _, field := range fields {
			value := strings.TrimSpace(values[field.key])
			if value == "" {
				continue
			}
			rows = append(rows, renderProviderCopyRow(field.label, value, false))
		}
		services := strings.Join(normalizedBusinessServices(values["provider_services"]), "\n")
		if services != "" {
			rows = append(rows, renderProviderCopyRow("Services offered", services, true))
		}
		if len(rows) > 0 {
			sections = append(sections,
				"<div><h3 style=\"margin:0 0 8px;\">Provider Information</h3>"+
					strings.Join(rows, "")+"</div>")
		}
	}

	if values["provider_payment_enabled"] == "1" {
		var rows []string
		fields := []struct {
			key   string
			label string
		}{
			{"provider_bkash", "bKash"},
			{"provider_nagad", "Nagad"},
			{"provider_rocket", "Rocket"},
		}
		for _, field := range fields {
			value := strings.TrimSpace(values[field.key])
			if value == "" {
				continue
			}
			rows = append(rows, renderProviderCopyRow(field.label, value, false))
		}

		instructions := strings.TrimSpace(values["provider_payment_instructions"])
		if instructions != "" {
			rows = append(rows,
				"<div style=\"margin-top:8px;\"><strong>Payment Instructions</strong>"+
					renderProviderCopyRow("Payment Instructions", instructions, true)+"</div>")
		}

		if len(rows) > 0 {
			sections = append(sections,
				"<div style=\"margin-top:14px;\"><h3 style=\"margin:0 0 8px;\">Manual Payment Details</h3>"+
					strings.Join(rows, "")+"</div>")
		}
	}

	if len(sections) == 0 {
		return ""
	}
	return "<section id=\"providerInfo\" style=\"margin-top:18px;padding:14px;border:1px solid rgba(128,128,128,.35);border-radius:12px;text-align:left;overflow-wrap:anywhere;\">" +
		strings.Join(sections, "") + "</section>"
}

// normalizedBusinessServices applies the same bounds to displayed and copied values.
func normalizedBusinessServices(raw string) []string {
	var services []string
	for _, line := range strings.Split(raw, "\n") {
		service := strings.TrimSpace(line)
		if service == "" {
			continue
		}
		runes := []rune(service)
		if len(runes) > 160 {
			service = string(runes[:160])
		}
		services = append(services, service)
		if len(services) >= 24 {
			break
		}
	}
	return services
}

// renderBusinessServicesHTML renders one escaped list item for each non-empty
// service line. Input is deliberately bounded for a small router and never
// interpreted as HTML.
func renderBusinessServicesHTML(raw string) string {
	services := normalizedBusinessServices(raw)
	if len(services) == 0 {
		return ""
	}
	var items []string
	for _, service := range services {
		items = append(items, "<li>"+html.EscapeString(service)+"</li>")
	}
	return "<ul class=\"business-services\">" + strings.Join(items, "") + "</ul>"
}

func buildPortalDisplaySettings(values map[string]string) portalDisplaySettings {
	settings := portalDisplaySettings{
		FreeTrialEnabled:             values["free_trial_enabled"] == "1",
		IdentitySMSOTPEnabled:        values["device_identity_mode"] == "risk_hybrid" && values["identity_sms_otp_enabled"] == "1",
		IdentityGoogleEnabled:        values["device_identity_mode"] == "risk_hybrid" && values["identity_google_account_enabled"] == "1",
		IdentityFacebookEnabled:      values["device_identity_mode"] == "risk_hybrid" && values["identity_facebook_account_enabled"] == "1",
		IdentityBrowserSignalEnabled: values["device_identity_mode"] == "risk_hybrid" && values["identity_browser_fingerprint_enabled"] == "1",
		IdentityDHCPSignalEnabled:    values["device_identity_mode"] == "risk_hybrid" && values["identity_dhcp_fingerprint_enabled"] == "1",
		IdentityRiskHybridEnabled:    values["device_identity_mode"] == "risk_hybrid",
		IdentityMandatoryFactorMisconfigured: values["device_identity_mode"] != "risk_hybrid" &&
			(values["identity_sms_otp_enabled"] == "1" ||
				values["identity_google_account_enabled"] == "1" ||
				values["identity_facebook_account_enabled"] == "1"),
		BusinessName:         strings.TrimSpace(values["provider_business_name"]),
		BusinessTagline:      strings.TrimSpace(values["provider_tagline"]),
		BusinessAddress:      strings.TrimSpace(values["provider_address"]),
		BusinessHours:        strings.TrimSpace(values["provider_opening_hours"]),
		BusinessServicesHTML: renderBusinessServicesHTML(values["provider_services"]),
	}

	// Never show an unusable offer. The handler repeats these checks before
	// authorization, so hiding the button is presentation rather than security.
	duration, durationSet := values["provider_pass_duration"]
	if !durationSet {
		duration = "5"
	}
	renewalPolicy, renewalErr := providerPassRenewalPolicyFromSettings(values)

	// Match the authorization handler defaults: an omitted rate means no cap.
	// An explicitly empty or malformed value is still rejected.
	uploadRate, uploadRateSet := values["provider_pass_upload_rate"]
	if !uploadRateSet {
		uploadRate = "0"
	}
	downloadRate, downloadRateSet := values["provider_pass_download_rate"]
	if !downloadRateSet {
		downloadRate = "0"
	}

	settings.ProviderPassEnabled =
		values["provider_pass_enabled"] == "1" &&
			validPositivePortalInteger(duration, 35791394) &&
			validNonNegativePortalInteger(uploadRate, 2147483647) &&
			validNonNegativePortalInteger(downloadRate, 2147483647) &&
			renewalErr == nil &&
			validProviderPassRenewalPolicy(strings.TrimSpace(renewalPolicy))

	settings.ProviderInfoHTML = renderProviderInfoHTML(values)
	return settings
}

// readPortalDisplaySettings runs one UCI process per page render. Any command
// or parse failure fails closed: no customer-facing optional offers/details.
func readPortalDisplaySettings() portalDisplaySettings {
	output, err := exec.Command("uci", "-q", "show", "openlink").Output()
	if err != nil {
		return portalDisplaySettings{}
	}
	values, err := parseOpenLinkUCIShow(output)
	if err != nil {
		return portalDisplaySettings{}
	}
	settings := buildPortalDisplaySettings(values)
	// Online payments stay hidden unless a private broker and an enabled plan
	// are both configured. This check is local-only and never contacts a gateway.
	settings.PaymentEnabled = paymentFeatureReady()
	settings.ManualPaymentEnabled = manualPaymentPortalEnabledFromSettings(values)
	return settings
}
