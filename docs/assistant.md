[NanoVercel](../README.md) / [Documentation](README.md)

# Use the assistant

## Check a machine in chat

Open the assistant and type **check health**, or select **Check health**. The assistant asks which machine to inspect. Pick a button or type the exact machine name. Names are case-insensitive. If two names match, use the button with the correct machine ID.

> **You** — Check health
> **NanoVercel** — Which machine should I check? Choose below or type its name.
> **You** — staging
> **NanoVercel** — Checking staging…

The output appears in the conversation and includes uptime, memory, root disk usage and failed systemd services. Type **cancel** while choosing a machine to dismiss the question. The chosen machine remains selected for follow-up questions.

This built-in check runs without an AI key. A remote machine needs a connected agent and [terminal access](operations.md#machine-terminals). The local control plane must support Linux tasks. Changes such as installations and deployments still use a review step.

## Connect Gemini

Follow the [Gemini service setup](../backend/gemini/README.md), then open **AI settings → Gemini** and save the server-provided model. Keep the Google API key in the Node service. The Go server and local service share a separate token.

Open-ended questions can send your prompt, selected machine summary and up to six recent messages to Google. Review pasted logs for sensitive information. Chat history is stored in the current browser tab. Use **Clear chat** to remove saved messages.

## Understand request limits

The local defaults are 5 requests per rolling minute and 20 per rolling 24 hours. Each admitted attempt counts, including failed calls. Counters reset on service restart. These limits are configurable and independent of Google's project quotas.

A local limit response includes a wait time. If Google returns HTTP 429, the service pauses new requests for at least 60 seconds. Check the project's usage in AI Studio before retrying. A daily quota may require a longer wait.
