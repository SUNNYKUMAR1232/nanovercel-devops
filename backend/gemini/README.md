# Gemini for NanoVercel chat

Use Node 24+ on the Go server. Run npm ci in backend/gemini and start the service with npm start. Keep it running separately alongside NanoVercel. It listens on 127.0.0.1 port 8796.

Set NANOVERCEL_GEMINI_TOKEN to the same random secret in both processes. Set GEMINI_API_KEY only in the Node service. Set GEMINI_MODEL in Go if needed (default gemini-3.1-flash-lite). Restart Go and choose Gemini in AI settings. Chat sends the selected machine summary, question and up to six history entries to Google. Responses arrive as one complete message.

Check your project and model limits in Google AI Studio. GEMINI_RPM and GEMINI_RPD in Node default to 5 and 20. These are local safeguards, not guaranteed free-tier allocations. Attempts including failures count against rolling minute and 24-hour windows. Counts are logged without prompts and reset on restart. Run one instance per project. Other clients and token quotas are outside this counter. A Google 429 pauses requests for at least 60 seconds. Check AI Studio if the quota remains exhausted.

Run npm test for the limiter tests.

NanoVercel allows five Gemini chat attempts per signed-in regular user in a rolling 24-hour window. A rejected request returns HTTP 429 with Retry-After. The primary administrator is exempt from this per-user limit, not the service-wide safeguards or Google quotas. Per-user counters are in memory and reset when the control plane restarts.
