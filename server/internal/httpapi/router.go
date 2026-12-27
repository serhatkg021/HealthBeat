package httpapi

import "net/http"

// Router, API'nin tamamıdır: agent'ların ve panelin rotaları.
func (d *Deps) Router() http.Handler {
	mux := http.NewServeMux()
	d.healthRoutes(mux)
	d.agentRoutes(mux)
	d.panelRoutes(mux)
	return d.middleware(mux)
}

// AgentRouter yalnızca agent'ların ihtiyaç duyduğu rotalardır; panelinkiler 404'tür. PANEL_HTTP_ADDR ayarlıyken dışarıya
// açık port bunu sunar (bkz. docs/DEPLOYMENT.md, "Agent ve panel portları").
func (d *Deps) AgentRouter() http.Handler {
	mux := http.NewServeMux()
	d.healthRoutes(mux)
	d.agentRoutes(mux)
	return d.middleware(mux)
}

// middleware, dıştan içe: istek kimliği → istemci IP'si → istek logu (panic kurtarma ve hata ayrıntısı dahil) → rotalar.
func (d *Deps) middleware(routes http.Handler) http.Handler {
	return withSecurityHeaders(withRequestID(d.resolveClientIP(d.requestLog(routes))))
}

func (d *Deps) healthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /readyz", handle(d.handleReadyz))
}

// agentRoutes dışarıya açık porttan her zaman erişilir: buraya yalnızca agent'ların (ya da agent kuran makinelerin)
// çağırdığı rotalar eklenir.
func (d *Deps) agentRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/metrics", d.requireHostAuth(handle(d.handleIngestMetrics)))
	// Agent paketi indirme, kimlik doğrulamasız. Yönetimi panelRoutes'tadır; bkz. agent_package_handlers.go.
	mux.HandleFunc("GET "+AgentDownloadPath+"{version}/{filename}", d.handleAgentDownload)
}

func (d *Deps) panelRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", handle(d.handleLogin))
	mux.HandleFunc("POST /api/v1/auth/refresh", handle(d.handleRefresh))
	mux.HandleFunc("POST /api/v1/auth/logout", handle(d.handleLogout))
	// Şifre sıfırlama (kimlik doğrulamasız; e-posta ile): bkz. password_reset_handlers.go.
	mux.HandleFunc("GET /api/v1/auth/options", d.handleAuthOptions)
	mux.HandleFunc("POST /api/v1/auth/forgot-password", handle(d.handleForgotPassword))
	mux.HandleFunc("POST /api/v1/auth/reset-password", handle(d.handleResetPassword))

	mux.HandleFunc("GET /api/v1/me", d.requireAuthEvenIfPasswordChangeDue(handle(d.handleGetMe)))
	mux.HandleFunc("PATCH /api/v1/me", d.requireAuth(handle(d.handleUpdateMe)))
	mux.HandleFunc("POST /api/v1/me/password", d.requireAuthEvenIfPasswordChangeDue(handle(d.handleChangeOwnPassword)))
	mux.HandleFunc("GET /api/v1/me/hosts", d.requireAuth(handle(d.handleGetMyHosts)))
	mux.HandleFunc("GET /api/v1/meta", d.requireAuth(d.handleMeta))

	mux.HandleFunc("GET /api/v1/organizations", d.requirePermission("organization.view", handle(d.handleListOrganizations)))
	mux.HandleFunc("POST /api/v1/organizations", d.requirePermission("organization.create", handle(d.handleCreateOrganization)))
	mux.HandleFunc("GET /api/v1/organizations/{id}", d.requirePermission("organization.view", handle(d.handleGetOrganization)))
	mux.HandleFunc("PUT /api/v1/organizations/{id}", d.requirePermission("organization.update", handle(d.handleUpdateOrganization)))
	mux.HandleFunc("DELETE /api/v1/organizations/{id}", d.requirePermission("organization.delete", handle(d.handleDeleteOrganization)))

	mux.HandleFunc("GET /api/v1/organizations/{id}/contacts", d.requirePermission("contact.view", handle(d.handleListContacts)))
	mux.HandleFunc("POST /api/v1/organizations/{id}/contacts", d.requirePermission("contact.edit", handle(d.handleCreateContact)))
	mux.HandleFunc("PUT /api/v1/contacts/{id}", d.requirePermission("contact.edit", handle(d.handleUpdateContact)))
	mux.HandleFunc("DELETE /api/v1/contacts/{id}", d.requirePermission("contact.edit", handle(d.handleDeleteContact)))

	mux.HandleFunc("GET /api/v1/organizations/{id}/notification-routes", d.requirePermission("notification.view", handle(d.handleListOrganizationRoutes)))
	mux.HandleFunc("GET /api/v1/organizations/{id}/notification-recipients", d.requirePermission("notification.view", handle(d.handleOrganizationRecipientCandidates)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/notification-routes", d.requirePermission("notification.view", handle(d.handleListHostRoutes)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/notification-recipients", d.requirePermission("notification.view", handle(d.handleHostRecipientCandidates)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/notification-preview", d.requirePermission("notification.view", handle(d.handleNotificationPreview)))
	mux.HandleFunc("GET /api/v1/notification-routes/system", d.requirePermission("settings.view", handle(d.handleListSystemRoutes)))
	mux.HandleFunc("GET /api/v1/notification-recipients/system", d.requirePermission("settings.view", handle(d.handleSystemRecipientCandidates)))
	mux.HandleFunc("POST /api/v1/notification-routes", d.requirePermission("notification.edit", handle(d.handleCreateRoute)))
	mux.HandleFunc("PUT /api/v1/notification-routes/{id}", d.requirePermission("notification.edit", handle(d.handleUpdateRoute)))
	mux.HandleFunc("DELETE /api/v1/notification-routes/{id}", d.requirePermission("notification.edit", handle(d.handleDeleteRoute)))

	// Sistem ayarları: bkz. settings_handlers.go.
	mux.HandleFunc("GET /api/v1/maintenance-windows", d.requirePermission("maintenance.view", handle(d.handleListMaintenance)))
	mux.HandleFunc("POST /api/v1/maintenance-windows/preview", d.requirePermission("maintenance.view", handle(d.handlePreviewMaintenance)))
	mux.HandleFunc("GET /api/v1/maintenance-windows/{id}", d.requirePermission("maintenance.view", handle(d.handleGetMaintenance)))
	mux.HandleFunc("POST /api/v1/maintenance-windows", d.requirePermission("maintenance.manage", handle(d.handleCreateMaintenance)))
	mux.HandleFunc("PUT /api/v1/maintenance-windows/{id}", d.requirePermission("maintenance.manage", handle(d.handleUpdateMaintenance)))
	mux.HandleFunc("DELETE /api/v1/maintenance-windows/{id}", d.requirePermission("maintenance.manage", handle(d.handleDeleteMaintenance)))
	mux.HandleFunc("POST /api/v1/maintenance-windows/{id}/end", d.requirePermission("maintenance.manage", handle(d.handleEndMaintenance)))
	mux.HandleFunc("POST /api/v1/maintenance-windows/{id}/end-occurrence", d.requirePermission("maintenance.manage", handle(d.handleEndOccurrence)))
	mux.HandleFunc("POST /api/v1/maintenance-windows/{id}/skip-next", d.requirePermission("maintenance.manage", handle(d.handleSkipNext)))

	mux.HandleFunc("GET /api/v1/settings", d.requirePermission("settings.view", handle(d.handleGetSettings)))
	mux.HandleFunc("PATCH /api/v1/settings", d.requirePermission("settings.manage", handle(d.handleUpdateSettings)))
	mux.HandleFunc("POST /api/v1/settings/reset", d.requirePermission("settings.manage", handle(d.handleResetSettings)))
	mux.HandleFunc("GET /api/v1/notification-channels", d.requirePermission("settings.view", handle(d.handleListChannels)))
	mux.HandleFunc("GET /api/v1/notification-channels/options", d.requirePermission("notification.view", handle(d.handleChannelOptions)))
	mux.HandleFunc("POST /api/v1/notification-channels", d.requirePermission("settings.manage", handle(d.handleCreateChannel)))
	mux.HandleFunc("DELETE /api/v1/notification-channels/{channel}", d.requirePermission("settings.manage", handle(d.handleDeleteChannel)))
	mux.HandleFunc("PATCH /api/v1/notification-channels/{channel}", d.requirePermission("settings.manage", handle(d.handleUpdateChannel)))
	mux.HandleFunc("POST /api/v1/notification-channels/{channel}/test", d.requirePermission("settings.manage", handle(d.handleTestChannel)))
	mux.HandleFunc("GET /api/v1/system-contacts", d.requirePermission("settings.view", handle(d.handleListSystemContacts)))
	mux.HandleFunc("POST /api/v1/system-contacts", d.requirePermission("settings.manage", handle(d.handleCreateSystemContact)))
	mux.HandleFunc("PUT /api/v1/system-contacts/{id}", d.requirePermission("settings.manage", handle(d.handleUpdateSystemContact)))
	mux.HandleFunc("DELETE /api/v1/system-contacts/{id}", d.requirePermission("settings.manage", handle(d.handleDeleteSystemContact)))

	mux.HandleFunc("GET /api/v1/users", d.requirePermission("user.view", handle(d.handleListUsers)))
	mux.HandleFunc("POST /api/v1/users", d.requirePermission("user.create", handle(d.handleCreateUser)))
	mux.HandleFunc("GET /api/v1/users/{id}", d.requirePermission("user.view", handle(d.handleGetUser)))
	mux.HandleFunc("PUT /api/v1/users/{id}", d.requirePermission("user.update", handle(d.handleUpdateUser)))
	mux.HandleFunc("DELETE /api/v1/users/{id}", d.requirePermission("user.delete", handle(d.handleDeleteUser)))

	mux.HandleFunc("GET /api/v1/users/{id}/organizations", d.requirePermission("user.view", handle(d.handleGetUserOrganizations)))
	mux.HandleFunc("PUT /api/v1/users/{id}/organizations", d.requirePermission("user.update", handle(d.handleSetUserOrganizations)))

	mux.HandleFunc("GET /api/v1/users/{id}/hosts", d.requirePermission("user.view", handle(d.handleGetUserHosts)))
	mux.HandleFunc("PUT /api/v1/users/{id}/hosts", d.requirePermission("user.update", handle(d.handleSetUserHosts)))
	mux.HandleFunc("POST /api/v1/users/{id}/hosts/by-organization", d.requirePermission("user.update", handle(d.handleAddUserHostsByOrganization)))

	mux.HandleFunc("POST /api/v1/hosts", d.requirePermission("host.create", handle(d.handleCreateHost)))
	mux.HandleFunc("GET /api/v1/hosts/{id}", d.requirePermission("host.view", handle(d.handleGetHost)))
	mux.HandleFunc("PUT /api/v1/hosts/{id}", d.requirePermission("host.update", handle(d.handleUpdateHost)))
	mux.HandleFunc("DELETE /api/v1/hosts/{id}", d.requirePermission("host.delete", handle(d.handleDeleteHost)))
	mux.HandleFunc("POST /api/v1/hosts/{id}/rotate-credentials", d.requirePermission("host.update", handle(d.handleRotateHostCredentials)))
	mux.HandleFunc("GET /api/v1/organizations/{id}/hosts", d.requirePermission("host.view", handle(d.handleListOrganizationHosts)))

	mux.HandleFunc("GET /api/v1/thresholds", d.requirePermission("threshold.view", handle(d.handleListThresholds)))
	mux.HandleFunc("POST /api/v1/thresholds", d.requirePermission("threshold.edit", handle(d.handleCreateThreshold)))
	mux.HandleFunc("GET /api/v1/thresholds/{id}", d.requirePermission("threshold.view", handle(d.handleGetThreshold)))
	mux.HandleFunc("PUT /api/v1/thresholds/{id}", d.requirePermission("threshold.edit", handle(d.handleUpdateThreshold)))
	mux.HandleFunc("DELETE /api/v1/thresholds/{id}", d.requirePermission("threshold.edit", handle(d.handleDeleteThreshold)))
	mux.HandleFunc("GET /api/v1/status-rules", d.requirePermission("threshold.view", handle(d.handleListStatusRules)))
	mux.HandleFunc("PUT /api/v1/status-rules", d.requirePermission("threshold.edit", handle(d.handleSetStatusRules)))

	mux.HandleFunc("GET /api/v1/alerts", d.requirePermission("alert.view", handle(d.handleListAlerts)))
	mux.HandleFunc("POST /api/v1/alerts/{id}/acknowledge", d.requirePermission("alert.acknowledge", handle(d.handleAcknowledgeAlert)))
	mux.HandleFunc("GET /api/v1/alerts/{id}/notifications", d.requirePermission("alert.view", handle(d.handleListAlertNotifications)))

	mux.HandleFunc("GET /api/v1/hosts/{id}/metrics", d.requirePermission("host.view", handle(d.handleGetHostMetrics)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/metrics/latest", d.requirePermission("host.view", handle(d.handleGetHostLatestMetric)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/thresholds", d.requirePermission("threshold.view", handle(d.handleGetHostThresholds)))
	mux.HandleFunc("PUT /api/v1/hosts/{id}/thresholds", d.requirePermission("threshold.edit", handle(d.handleSetHostThresholds)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/status-rules", d.requirePermission("threshold.view", handle(d.handleGetHostStatusRules)))
	mux.HandleFunc("PUT /api/v1/hosts/{id}/status-rules", d.requirePermission("threshold.edit", handle(d.handleSetHostStatusRules)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/disk-alerts", d.requirePermission("host.view", handle(d.handleGetDiskAlerts)))
	mux.HandleFunc("PUT /api/v1/hosts/{id}/disk-alerts", d.requirePermission("host.update", handle(d.handleSetDiskAlerts)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/docker", d.requirePermission("host.view", handle(d.handleGetHostDocker)))
	mux.HandleFunc("GET /api/v1/hosts/{id}/services", d.requirePermission("host.view", handle(d.handleGetHostServices)))
	mux.HandleFunc("PUT /api/v1/hosts/{id}/watched-services", d.requirePermission("host.update", handle(d.handleSetWatchedServices)))

	mux.HandleFunc("GET /api/v1/audit-logs", d.requirePermission("audit.view", handle(d.handleListAuditLogs)))

	// Sistem Araçları: bkz. system_handlers.go.
	mux.HandleFunc("GET /api/v1/system/queue", d.requirePermission("system.queue.view", handle(d.handleQueueStatus)))
	mux.HandleFunc("GET /api/v1/system/queue/items", d.requirePermission("system.queue.view", handle(d.handleQueueItems)))
	mux.HandleFunc("GET /api/v1/system/cache", d.requirePermission("system.cache.view", handle(d.handleCacheStatus)))
	mux.HandleFunc("GET /api/v1/system/logs", d.requirePermission("system.logs.view", handle(d.handleLogFiles)))
	mux.HandleFunc("GET /api/v1/system/logs/entries", d.requirePermission("system.logs.view", handle(d.handleLogEntries)))
	mux.HandleFunc("GET /api/v1/system/logs/download", d.requirePermission("system.logs.view", handle(d.handleLogDownload)))

	// Agent paketlerinin yönetimi (indirme agentRoutes'ta): bkz. agent_package_handlers.go.
	mux.HandleFunc("GET /api/v1/agent-packages", d.requirePermission("agent.package.manage", handle(d.handleListAgentPackages)))
	mux.HandleFunc("POST /api/v1/agent-packages", d.requirePermission("agent.package.manage", handle(d.handleUploadAgentPackage)))
	mux.HandleFunc("DELETE /api/v1/agent-packages/{id}", d.requirePermission("agent.package.manage", handle(d.handleDeleteAgentPackage)))
	mux.HandleFunc("GET /api/v1/agent-packages/{id}/downloads", d.requirePermission("agent.package.manage", handle(d.handleListAgentPackageDownloads)))

	mux.HandleFunc("GET /api/v1/dashboard/summary", d.requirePermission("dashboard.view", handle(d.handleDashboardSummary)))
	mux.HandleFunc("GET /api/v1/dashboard/overview", d.requirePermission("dashboard.view", handle(d.handleDashboardOverview)))
}

// withSecurityHeaders, her yanıta tarayıcı güvenlik başlıklarını ekler: içerik türü tahmin edilmez ve bu adrese bundan
// sonra yalnızca HTTPS ile gelinir (server zaten düz HTTP sunmaz). Panelin kendi başlıkları nginx'tedir.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Strict-Transport-Security", "max-age=31536000")
		next.ServeHTTP(w, r)
	})
}
