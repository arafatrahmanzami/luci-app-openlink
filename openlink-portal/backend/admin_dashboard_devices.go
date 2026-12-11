package main

import "strings"

type adminDashboardDeviceSummary struct {
	OpenNDSAvailable             bool `json:"opennds_available"`
	AuthenticatedClients         int  `json:"authenticated_clients"`
	PreauthenticatedClients      int  `json:"preauthenticated_clients"`
	OpenNDSClientCount            int  `json:"opennds_client_count"`
	AllowlistAvailable           bool `json:"allowlist_available"`
	AllowlistEnabled             bool `json:"allowlist_enabled"`
	AllowlistPendingRestart      bool `json:"allowlist_pending_restart"`
	AllowlistSavedCount          int  `json:"allowlist_saved_count"`
	AllowlistAppliedCount        int  `json:"allowlist_applied_count"`
	AllowlistedOnlineCount       int  `json:"allowlisted_online_count"`
	BlockedStateAvailable        bool `json:"blocked_state_available"`
	BlockedEnabled               bool `json:"blocked_enabled"`
	BlockedPendingApply           bool `json:"blocked_pending_apply"`
	BlockedSavedCount            int  `json:"blocked_saved_count"`
	BlockedApplyRecorded          bool `json:"blocked_apply_recorded"`
}

func buildAdminDashboardDeviceSummary(
	clients []adminOpenNDSClientRecord,
	openNDSAvailable bool,
	allowlist macAllowlistState,
	allowlistErr error,
	blocked blockedDeviceState,
	blockedErr error,
) adminDashboardDeviceSummary {
	summary := adminDashboardDeviceSummary{
		OpenNDSAvailable:      openNDSAvailable,
		AllowlistAvailable:    allowlistErr == nil,
		BlockedStateAvailable: blockedErr == nil,
	}
	if openNDSAvailable {
		summary.OpenNDSClientCount = len(clients)
		for _, client := range clients {
			switch client.State {
			case ndsStateAuthenticated:
				summary.AuthenticatedClients++
			case ndsStatePreauthenticated:
				summary.PreauthenticatedClients++
			}
		}
	}

	if allowlistErr == nil {
		summary.AllowlistEnabled = allowlist.Enabled
		summary.AllowlistPendingRestart = allowlist.PendingRestart
		for _, device := range allowlist.Devices {
			if device.Enabled {
				summary.AllowlistSavedCount++
			}
		}
		summary.AllowlistAppliedCount = len(allowlist.AppliedEntries)
		if openNDSAvailable && allowlist.Enabled && !allowlist.PendingRestart {
			appliedMACs := make(map[string]struct{}, len(allowlist.AppliedEntries))
			for _, entry := range allowlist.AppliedEntries {
				if mac := preemptiveMACFromUCIValue(entry); mac != "" {
					appliedMACs[strings.ToLower(mac)] = struct{}{}
				}
			}
			for _, client := range clients {
				if client.State != ndsStateAuthenticated {
					continue
				}
				if _, exists := appliedMACs[strings.ToLower(client.MAC)]; exists {
					summary.AllowlistedOnlineCount++
				}
			}
		}
	}

	if blockedErr == nil {
		summary.BlockedEnabled = blocked.Enabled
		summary.BlockedPendingApply = blockedStateNeedsApply(blocked)
		summary.BlockedSavedCount = len(blocked.Devices)
		summary.BlockedApplyRecorded = blocked.Enabled &&
			blocked.Applied &&
			!summary.BlockedPendingApply &&
			len(blocked.AppliedMACs) > 0 &&
			len(blocked.AppliedPorts) > 0
	}
	return summary
}

func readAdminDashboardDeviceSummary(clients []adminOpenNDSClientRecord, openNDSAvailable bool) adminDashboardDeviceSummary {
	macAllowlistMu.Lock()
	allowlist, allowlistErr := loadMACAllowlistStateLocked()
	macAllowlistMu.Unlock()

	blockedDeviceMu.Lock()
	blocked, blockedErr := loadBlockedDeviceStateLocked()
	blockedDeviceMu.Unlock()

	return buildAdminDashboardDeviceSummary(
		clients, openNDSAvailable, allowlist, allowlistErr, blocked, blockedErr,
	)
}
