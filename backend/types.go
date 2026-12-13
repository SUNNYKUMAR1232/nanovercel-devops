package main

type Project struct {
	DetectedCommands string            `json:"detectedCommands,omitempty"`
	ID               string            `json:"id"`
	TenantID         string            `json:"tenantId,omitempty"`
	OwnerUserID      string            `json:"ownerUserId,omitempty"`
	Name             string            `json:"name"`
	Stack            string            `json:"stack"` // frontend-static | nextjs-standalone | node | python | go | static
	Role             string            `json:"role"`  // fullstack | frontend | backend
	RepoURL          string            `json:"repoUrl"`
	Branch           string            `json:"branch"`
	AppDir           string            `json:"appDir"`
	RootDir          string            `json:"rootDir"`      // optional monorepo subdir (e.g. "frontend", "backend")
	PublishDir       string            `json:"publishDir"`   // static output subdir (e.g. "dist", "build", "out", ".")
	ApiBackendID     string            `json:"apiBackendId"` // optional backend project ID for Caddy /api/* proxy
	Port             int               `json:"port"`
	BuildCmd         string            `json:"buildCmd"`
	StartCmd         string            `json:"startCmd"`
	Host             string            `json:"host"`
	DomainSSL        bool              `json:"domainSsl"`
	ServiceName      string            `json:"serviceName"`
	HealthPath       string            `json:"healthPath"`
	EnvVars          map[string]string `json:"envVars"`
	GeneratedSecrets []string `json:"generatedSecrets,omitempty"`
	EncryptedEnvVars map[string]string `json:"encryptedEnvVars,omitempty"`
	SecretUpdatedAt  string            `json:"secretUpdatedAt,omitempty"`
	ComposeFile      string            `json:"composeFile,omitempty"`
	MigrationServices []string         `json:"migrationServices,omitempty"`
	ComposePublicService string        `json:"composePublicService,omitempty"`
	LastCommit       string            `json:"lastCommit"`
	LastStatus       string            `json:"lastStatus"`
	LastDeploy       string            `json:"lastDeploy"`
	WebhookKey       string            `json:"webhookKey"`
	AutoDeploy       *bool             `json:"autoDeploy,omitempty"`
	AutoWebhook      *bool             `json:"autoWebhook,omitempty"`
	AutoSubdomain    *bool             `json:"autoSubdomain,omitempty"`
	SubdomainLabel   string            `json:"subdomainLabel,omitempty"`
	AutoHeal         bool              `json:"autoHeal"`
	MachineID        string            `json:"machineId,omitempty"`
	ActiveMachineID  string            `json:"activeMachineId,omitempty"`
	DeletedAt        string            `json:"deletedAt,omitempty"`
}

type DeploymentRecord struct {
	detection         *runtimeDetection
	ID                string `json:"id"`
	ProjectID         string `json:"projectId"`
	Status            string `json:"status"`
	Stage             string `json:"stage"`
	StartedAt         string `json:"startedAt"`
	FinishedAt        string `json:"finishedAt"`
	Commit            string `json:"commit"`
	Summary           string `json:"summary,omitempty"`
	Trigger           string `json:"trigger"`
	Log               string `json:"log"`
	MachineID         string `json:"machineId,omitempty"`
	PreviousMachineID string `json:"previousMachineId,omitempty"`
	MachineAction     string `json:"machineAction,omitempty"`
	CancelRequested   bool   `json:"cancelRequested,omitempty"`
	CanCancel         bool   `json:"canCancel,omitempty"`
	ClaimedAt         string `json:"claimedAt,omitempty"`
}

type BackupSchedule struct {
	ID        string `json:"id"`
	TenantID  string `json:"tenantId,omitempty"`
	ProjectID string `json:"projectId"`
	MachineID string `json:"machineId"`
	Frequency string `json:"frequency"` // daily | weekly | monthly
	Hour      int    `json:"hour"`
	Retention int    `json:"retention"`
	Enabled   bool   `json:"enabled"`
	LastRun   string `json:"lastRun,omitempty"`
	NextRun   string `json:"nextRun"`
	CreatedAt string `json:"createdAt"`
}

type BackupJob struct {
	ID         string `json:"id"`
	ScheduleID string `json:"scheduleId"`
	ProjectID  string `json:"projectId"`
	MachineID  string `json:"machineId"`
	Status     string `json:"status"` // queued | running | ready | failed
	QueuedAt   string `json:"queuedAt"`
	StartedAt  string `json:"startedAt,omitempty"`
	FinishedAt string `json:"finishedAt,omitempty"`
	Name       string `json:"name,omitempty"`
	Size       string `json:"size,omitempty"`
	Retention  int    `json:"retention,omitempty"`
	Error      string `json:"error,omitempty"`
}

type MachineDeploymentJob struct {
	InspectRepository bool    `json:"inspectRepository,omitempty"`
	DeploymentID      string  `json:"deploymentId"`
	TargetCommit      string  `json:"targetCommit,omitempty"`
	Action            string  `json:"action,omitempty"`
	Project           Project `json:"project"`
}

type MachineRuntimeConfig struct {
	MainDomain    string    `json:"mainDomain,omitempty"`
	MainDomainSSL bool      `json:"mainDomainSsl,omitempty"`
	Projects      []Project `json:"projects"`
}

type IncidentRecord struct {
	Timestamp string `json:"timestamp"`
	ProjectID string `json:"projectId"`
	Message   string `json:"message"`
	Action    string `json:"action"`
}

type SecurityConfig struct {
	RateLimitEnabled  bool     `json:"rateLimitEnabled"`
	RequestsPerMin    int      `json:"requestsPerMin"`
	BurstSize         int      `json:"burstSize"`
	LoginMaxAttempts  int      `json:"loginMaxAttempts"`
	LoginLockoutSec   int      `json:"loginLockoutSec"`
	SecurityHeaders   bool     `json:"securityHeaders"`
	TrustCloudflare   bool     `json:"trustCloudflare"`
	RequireCloudflare bool     `json:"requireCloudflare"`
	BlockedIPs        []string `json:"blockedIps"`
	CFZoneID          string   `json:"cfZoneId,omitempty"`
	CFAPITokenSet     bool     `json:"cfApiTokenSet,omitempty"`
	CFSecurityLevel   string   `json:"cfSecurityLevel,omitempty"`
	CFBotFightMode    bool     `json:"cfBotFightMode,omitempty"`
	CFWafRateLimit    int      `json:"cfWafRateLimit,omitempty"`
	LastCFSyncAt      string   `json:"lastCfSyncAt,omitempty"`
	LastCFSyncStatus  string   `json:"lastCfSyncStatus,omitempty"`
}

type DNSAutoConfig struct {
	Enabled        bool   `json:"enabled"`
	Provider       string `json:"provider"` // dnsexit | cloudflare
	TokenSet       bool   `json:"tokenSet,omitempty"`
	ZoneOrDomain   string `json:"zoneOrDomain,omitempty"`
	CreateWildcard bool   `json:"createWildcard"`
	AutoSyncApps   bool   `json:"autoSyncApps"`
	Proxied        bool   `json:"proxied,omitempty"`
	LastSyncAt     string `json:"lastSyncAt,omitempty"`
	LastSyncStatus string `json:"lastSyncStatus,omitempty"`
}

type GroqAIConfig struct {
	KeySet   bool   `json:"keySet,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
}

type GitHubConfig struct {
	TokenSet    bool `json:"tokenSet,omitempty"`
	AutoWebhook bool `json:"autoWebhook"`
}

type Tenant struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	CreatedAt     string `json:"createdAt"`
	Demo          bool   `json:"demo,omitempty"`
	MainDomain    string `json:"mainDomain,omitempty"`
	MainDomainSSL bool   `json:"mainDomainSsl,omitempty"`
}

type TenantUser struct {
	LastLoginAt          string `json:"lastLoginAt,omitempty"`
	LastLoginMethod      string `json:"lastLoginMethod,omitempty"`
	LoginCount           int    `json:"loginCount,omitempty"`
	MarketingOptInAt     string `json:"marketingOptInAt,omitempty"`
	ID                   string `json:"id"`
	Email                string `json:"email"`
	PasswordHash         string `json:"passwordHash,omitempty"`
	Salt                 string `json:"salt,omitempty"`
	TenantID             string `json:"tenantId"`
	Role                 string `json:"role"` // owner | member | demo
	GitHubLogin          string `json:"githubLogin,omitempty"`
	GitHubInstallationID int64  `json:"githubInstallationId,omitempty"`
	GoogleSub            string `json:"googleSub,omitempty"`
	CreatedAt            string `json:"createdAt"`
}

type DemoProject struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Stack     string `json:"stack"`
	CreatedAt string `json:"createdAt"`
}

type Machine struct {
	CPUPercent      *float64                `json:"cpuPercent,omitempty"`
	Uptime          string                  `json:"uptime,omitempty"`
	ID              string                  `json:"id"`
	TenantID        string                  `json:"tenantId"`
	Name            string                  `json:"name"`
	Provider        string                  `json:"provider"` // local | aws | oracle | vps
	PublicIP        string                  `json:"publicIp,omitempty"`
	DetectedIP      string                  `json:"detectedIp,omitempty"`
	IPOverride      string                  `json:"ipOverride,omitempty"`
	AgentVersion    string                  `json:"agentVersion,omitempty"`
	CaddyStatus     string                  `json:"caddyStatus,omitempty"`
	ServicesUpdated string                  `json:"servicesUpdated,omitempty"`
	ProjectChecks   map[string]projectCheck `json:"-"`
	ServiceStatuses map[string]string       `json:"serviceStatuses,omitempty"`
	AgentToken      string                  `json:"agentToken,omitempty"`
	Status          string                  `json:"status"` // pending | connected
	Load1m          float64                 `json:"load1m,omitempty"`
	MemUsedMB       int64                   `json:"memUsedMB,omitempty"`
	MemTotalMB      int64                   `json:"memTotalMB,omitempty"`
	MemPercent      float64                 `json:"memPercent,omitempty"`
	DiskUsed        string                  `json:"diskUsed,omitempty"`
	DiskTotal       string                  `json:"diskTotal,omitempty"`
	DiskPctNum      float64                 `json:"diskPctNum,omitempty"`
	LastSeen        string                  `json:"lastSeen,omitempty"`
	CreatedAt       string                  `json:"createdAt"`
}

type State struct {
	DockerHistory   map[string][]dockerAction `json:"dockerHistory,omitempty"`
	GitHubLinks     map[string]githubLink     `json:"githubLinks,omitempty"`
	Projects        []Project                 `json:"projects"`
	Deployments     []DeploymentRecord        `json:"deployments"`
	BackupSchedules []BackupSchedule          `json:"backupSchedules,omitempty"`
	BackupJobs      []BackupJob               `json:"backupJobs,omitempty"`
	Incidents       []IncidentRecord          `json:"incidents"`
	Tenants         []Tenant                  `json:"tenants,omitempty"`
	Users           []TenantUser              `json:"users,omitempty"`
	Machines        []Machine                 `json:"machines,omitempty"`
	DemoProjects    []DemoProject             `json:"demoProjects,omitempty"`
	DemoUsageDate   string                    `json:"demoUsageDate,omitempty"`
	DemoChatCount   int                       `json:"demoChatCount,omitempty"`
	MainDomain      string                    `json:"mainDomain,omitempty"`
	MainDomainSSL   bool                      `json:"mainDomainSsl,omitempty"`
	Security        SecurityConfig            `json:"security"`
	DNSAuto         DNSAutoConfig             `json:"dnsAuto"`
	GroqAI          GroqAIConfig              `json:"groqAi"`
	GitHub          GitHubConfig              `json:"github"`
}

type SystemMetrics struct {
	CPUPercent  *float64 `json:"cpuPercent,omitempty"`
	Hostname    string   `json:"hostname"`
	Uptime      string   `json:"uptime"`
	LoadAvg     string   `json:"loadAvg"`
	Load1m      float64  `json:"load1m"`
	MemTotalMB  int64    `json:"memTotalMB"`
	MemUsedMB   int64    `json:"memUsedMB"`
	MemPercent  float64  `json:"memPercent"`
	SwapTotalMB int64    `json:"swapTotalMB"`
	SwapUsedMB  int64    `json:"swapUsedMB"`
	DiskTotal   string   `json:"diskTotal"`
	DiskUsed    string   `json:"diskUsed"`
	DiskAvail   string   `json:"diskAvail"`
	DiskPercent string   `json:"diskPercent"`
	DiskPctNum  float64  `json:"diskPctNum"`
	PostgresUp  bool     `json:"postgresUp"`
	CaddyUp     bool     `json:"caddyUp"`
	Timestamp   string   `json:"timestamp"`
}

type MetricSample struct {
	Time       string  `json:"t"`
	MemPercent float64 `json:"mem"`
	Load1m     float64 `json:"load"`
}

type BackupInfo struct {
	Name      string `json:"name"`
	Size      string `json:"size"`
	CreatedAt string `json:"createdAt"`
}

type DiskEntry struct {
	Path string `json:"path"`
	Size string `json:"size"`
}
