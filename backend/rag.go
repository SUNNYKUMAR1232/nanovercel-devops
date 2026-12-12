package main

import (
	_ "embed"
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"
)

//go:embed README.md
var embeddedReadme string

//go:embed PRODUCT_FEATURES.md
var embeddedProductFeatures string

// DocChunk represents a searchable section of NanoVercel product documentation.
type DocChunk struct {
	ID      string
	Title   string
	Content string
	tokens  map[string]int
	length  int
}

var (
	ragOnce   sync.Once
	ragChunks []DocChunk
	ragIDF    map[string]float64
)

// synonymMap expands common user terms to NanoVercel product terminology.
var synonymMap = map[string][]string{
	"ssl":       {"https", "tls", "caddy", "letsencrypt", "certificate", "domain"},
	"https":     {"ssl", "tls", "caddy", "letsencrypt", "domain"},
	"db":        {"postgres", "postgresql", "pg_dump", "backup", "snapshot", "database"},
	"database":  {"postgres", "postgresql", "pg_dump", "backup", "snapshot"},
	"domain":    {"dns", "autodns", "caddy", "host", "ssl"},
	"dns":       {"autodns", "domain", "cloudflare", "route53", "caddy"},
	"deploy":    {"build", "git", "webhook", "rollback", "stack", "systemd"},
	"crash":     {"watchdog", "auto-heal", "restart", "incident", "systemd", "logs"},
	"down":      {"watchdog", "auto-heal", "restart", "healthcheck", "502"},
	"502":       {"caddy", "port", "systemd", "healthcheck", "restart"},
	"ram":       {"memory", "swap", "storage", "cleanup", "oom"},
	"disk":      {"storage", "cleanup", "vacuum", "cache", "npm"},
	"auth":      {"security", "ratelimit", "lockout", "password", "hmac", "cookie"},
	"login":     {"security", "lockout", "password", "clear_lockouts"},
	"cors":      {"apiBackendId", "proxy", "frontend", "backend"},
	"monorepo":  {"rootDir", "frontend", "backend", "subdirectory"},
	"static":    {"frontend-static", "publishDir", "spa", "vite", "react"},
	"tunnel":    {"cloudflare", "cloudflared", "https"},
	"terminal":  {"ssh", "pty", "shell", "console"},
	"env":       {"dotenv", "environment", "set_env_and_deploy"},
}

func initRAGIndex() {
	ragOnce.Do(func() {
		chunks := parseMarkdownChunks("README", embeddedReadme)
		chunks = append(chunks, parseMarkdownChunks("PRODUCT_FEATURES", embeddedProductFeatures)...)
		chunks = append(chunks, builtinProductFeatureDocs()...)

		df := make(map[string]int)
		for i := range chunks {
			toks := tokenize(chunks[i].Title + " " + chunks[i].Title + " " + chunks[i].Content)
			tf := make(map[string]int, len(toks))
			for _, t := range toks {
				tf[t]++
			}
			chunks[i].tokens = tf
			chunks[i].length = len(toks)
			for t := range tf {
				df[t]++
			}
		}

		n := float64(len(chunks))
		idf := make(map[string]float64, len(df))
		for t, count := range df {
			idf[t] = math.Log(1.0 + (n-float64(count)+0.5)/(float64(count)+0.5))
		}

		ragChunks = chunks
		ragIDF = idf
	})
}

func parseMarkdownChunks(prefix, md string) []DocChunk {
	lines := strings.Split(md, "\n")
	var chunks []DocChunk
	title := prefix
	var buf strings.Builder

	flush := func() {
		body := strings.TrimSpace(buf.String())
		if body != "" {
			chunks = append(chunks, DocChunk{
				ID:      prefix + ":" + title,
				Title:   title,
				Content: body,
			})
		}
		buf.Reset()
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "### ") {
			flush()
			title = strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			continue
		}
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	flush()
	return chunks
}

func builtinProductFeatureDocs() []DocChunk {
	return []DocChunk{
		{
			ID: "guide:overview", Title: "What is NanoVercel? Control plane, projects and machine agents",
			Content: "NanoVercel is a self-hosted dashboard for deploying Git projects. The control plane queues work and tracks history. Machine agents report heartbeats, claim deployments and configure routes. Resources shows connected machines. Projects shows runtime status. History shows build stages and logs. A successful build does not guarantee a healthy application.",
		},
		{
			ID: "guide:automation", Title: "Deploy project automation, GitHub webhooks and automatic subdomains",
			Content: "Deploy project accepts a Git URL or a connected GitHub repository. Choose the branch and deployment machine. Auto deploy queues the initial deployment and permits updates for new commits. With it off, deploy manually. GitHub webhook registration is independent and requires permission to manage hooks. Subdomain setup needs a workspace main domain and DNS pointing to the target. Turn it off to enter a custom domain.",
		},
		{
			ID: "guide:terminal", Title: "Terminal machine picker and default machine",
			Content: "Choose a connected machine in Terminal. Set as default stores its ID in the browser per account and workspace. This setting does not move projects. For an unavailable shell check the machine heartbeat and agent setup in Resources.",
		},
		{
			ID: "guide:analytics", Title: "Web Analytics tracking script and pageviews",
			Content: "Select the project in Web Analytics, expand Analytics tracking and copy its script into the project HTML before the closing head tag. Redeploy and visit the dedicated project domain. The report refreshes every ten seconds.",
		},
		{
			ID:    "feature:stacks",
			Title: "Supported Stacks & Build Presets",
			Content: "NanoVercel supports 5 stacks: nextjs-standalone (Next.js SSR), frontend-static (React/Vite/Vue/Svelte SPA served by Caddy at 0 MB RAM using publishDir like dist/build/out), node (Express/Node.js), python (FastAPI/Uvicorn), and go (compiled binary). Each project runs via systemd (except frontend-static) and is reverse-proxied by Caddy.",
		},
		{
			ID:    "feature:actions",
			Title: "Built-in 1-Click AI Actions",
			Content: "Supported AI actions: restart_project (restarts systemd service), deploy_project (pulls git, builds, restarts), create_and_deploy_project (registers new GitHub repoUrl with stack/name/port/envVars and deploys), set_env_and_deploy (updates .env variables and redeploys), fix_git_safe_dir (fixes git dubious ownership), sync_caddy (regenerates Caddyfile and reloads), cleanup_storage (prunes npm/.next/apt/journal caches), sync_autodns (syncs DNS records), clear_lockouts (clears IP auth lockouts).",
		},
		{
			ID:    "feature:domains-ssl",
			Title: "Domains, Caddy Reverse Proxy & Auto-HTTPS SSL",
			Content: "NanoVercel uses Caddy for automatic HTTPS. Configure a main domain in Settings or a custom project domain. If DNS automation is enabled and configured, it can update managed DNS records. Verify DNS points to the deployment machine before diagnosing certificate errors.",
		},
		{
			ID:    "feature:security",
			Title: "Security, Rate Limiting & IP Lockouts",
			Content: "NanoVercel includes built-in rate limiting (requestsPerMin, burstSize), security headers (HSTS, X-Frame-Options, etc.), HMAC cookie authentication, and automatic IP lockouts after failed login attempts. Use clear_lockouts to clear login lockouts. The read-only GET /api/metrics endpoint has a separate, higher request budget so dashboard polling does not consume the general API quota.",
		},
		{
			ID:    "feature:postgres",
			Title: "PostgreSQL Ops & Backups",
			Content: "NanoVercel inspects local PostgreSQL databases, reports table/DB sizes, and creates gzipped pg_dump (.sql.gz) snapshots with 10-backup retention. Backups can be triggered and downloaded from the dashboard.",
		},
		{
			ID:    "feature:watchdog",
			Title: "Watchdog, Auto-Heal & Live Telemetry",
			Content: "Every 15 seconds, NanoVercel checks systemd service status and probes HTTP healthchecks. Crashed services are automatically restarted and logged to Incidents. Real-time journalctl logs stream via SSE, alongside /proc CPU, RAM, and disk metrics.",
		},
	}
}

func tokenize(s string) []string {
	s = strings.ToLower(s)
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) < 2 {
			continue
		}
		out = append(out, f)
	}
	return out
}

// RetrieveRelevantDocs returns the topK most relevant product documentation chunks for a query.
func RetrieveRelevantDocs(query string, topK int) []DocChunk {
	initRAGIndex()
	if topK <= 0 || len(ragChunks) == 0 {
		return nil
	}

	qTokens := tokenize(query)
	if len(qTokens) == 0 {
		return nil
	}

	// Expand query with domain synonyms (lower weight)
	expanded := make(map[string]float64, len(qTokens)*2)
	for _, t := range qTokens {
		expanded[t] = 1.0
		if syns, ok := synonymMap[t]; ok {
			for _, s := range syns {
				if _, exists := expanded[s]; !exists {
					expanded[s] = 0.45
				}
			}
		}
	}

	avgLen := 0.0
	for _, c := range ragChunks {
		avgLen += float64(c.length)
	}
	avgLen /= float64(len(ragChunks))
	if avgLen == 0 {
		avgLen = 1
	}

	type scored struct {
		chunk DocChunk
		score float64
	}
	const k1 = 1.2
	const b = 0.75

	results := make([]scored, 0, len(ragChunks))
	qLower := strings.ToLower(query)
	for _, c := range ragChunks {
		score := 0.0
		for term, weight := range expanded {
			tf := float64(c.tokens[term])
			if tf == 0 {
				continue
			}
			idf := ragIDF[term]
			num := tf * (k1 + 1.0)
			den := tf + k1*(1.0-b+b*(float64(c.length)/avgLen))
			score += weight * idf * (num / den)
		}
		if strings.Contains(strings.ToLower(c.Title), qLower) {
			score += 2.5
		}
		if score > 0 {
			results = append(results, scored{chunk: c, score: score})
		}
	}

	sort.Slice(results, func(i, j int) bool {
		return results[i].score > results[j].score
	})

	if len(results) > topK {
		results = results[:topK]
	}
	out := make([]DocChunk, len(results))
	for i, r := range results {
		out[i] = r.chunk
	}
	return out
}

// formatRAGContext formats retrieved chunks into a compact, token-efficient prompt block.
func formatRAGContext(chunks []DocChunk) (string, []string) {
	if len(chunks) == 0 {
		return "", nil
	}
	var sb strings.Builder
	sources := make([]string, 0, len(chunks))
	sb.WriteString("PRODUCT DOCS (RAG):\n")
	for _, c := range chunks {
		sources = append(sources, c.Title)
		content := c.Content
		if len(content) > 600 {
			content = content[:600] + "..."
		}
		sb.WriteString("### " + c.Title + "\n" + content + "\n")
	}
	return sb.String(), sources
}
