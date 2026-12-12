import { createServer } from "node:http"
import { GoogleGenAI } from "@google/genai"
import { Quota } from "./quota.ts"

const { GEMINI_API_KEY, NANOVERCEL_GEMINI_TOKEN, GEMINI_RPM, GEMINI_RPD } = process.env
if (!GEMINI_API_KEY || !NANOVERCEL_GEMINI_TOKEN) throw Error("Missing Gemini key or service token")
const ai = new GoogleGenAI({ apiKey: GEMINI_API_KEY, vertexai: false,
  httpOptions: { timeout: 90000, retryOptions: { attempts: 1 } } })
const quota = new Quota(Number(GEMINI_RPM ?? 5), Number(GEMINI_RPD ?? 20))

createServer(async (req, res) => {
  function fail(status: number, error: string, retry?: number) {
    if (retry) res.setHeader("Retry-After", retry)
    res.writeHead(status, {"Content-Type": "application/json"})
    res.end(JSON.stringify({error}))
  }
  if (req.method !== "POST" || req.url !== "/chat" ||
      req.headers.authorization !== "Bearer " + NANOVERCEL_GEMINI_TOKEN) return fail(403, "Forbidden")
  let input
  try {
    let raw = ""
    req.setEncoding("utf8")
    for await (const chunk of req) {
      raw += chunk
      if (raw.length > 1048576) return fail(413, "Input too large")
    }
    input = JSON.parse(raw)
    if (!input?.model || !input.system || !input.contents?.length) return fail(400, "Invalid input")
  } catch { return fail(400, "Invalid input") }
  const wait = quota.reserve(Date.now())
  if (wait) return fail(429, "Gemini request limit reached. Retry in " + wait + " seconds.", wait)
  console.info(JSON.stringify({time: new Date(), minute: quota.minute.length, day: quota.day.length}))
  try {
    const result = await ai.models.generateContent({model: input.model, contents: input.contents,
      config: {systemInstruction: input.system, temperature: 0.2}})
    const answer = result.text
    if (!answer) return fail(502, "Gemini returned no text.")
    res.writeHead(200, {"Content-Type": "application/x-ndjson"})
    res.end(JSON.stringify({delta: answer}) + "\n" + JSON.stringify({done:true}) + "\n")
  } catch (err) {
    if (err instanceof Error && "status" in err && err.status === 429) {
      quota.exhausted(Date.now())
      return fail(429, "Gemini quota exhausted. Check AI Studio limits before retrying.", 60)
    }
    fail(502, "Gemini request failed. Check the server key and model.")
  }
}).listen(8796, "127.0.0.1")
