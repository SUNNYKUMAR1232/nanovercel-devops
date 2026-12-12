export class Quota {
  minute: number[] = []
  day: number[] = []
  blockedUntil = 0
  readonly rpm: number
  readonly rpd: number
  constructor(rpm: number, rpd: number) {
    this.rpm = rpm
    this.rpd = rpd
    if (![rpm, rpd].every(n => Number.isSafeInteger(n) && n > 0)) throw Error("Invalid Gemini limits")
  }
  reserve(now: number) {
    this.minute = this.minute.filter(t => t + 60000 > now)
    this.day = this.day.filter(t => t + 86400000 > now)
    const until = Math.max(this.blockedUntil,
      this.minute.length >= this.rpm ? this.minute[0] + 60000 : 0,
      this.day.length >= this.rpd ? this.day[0] + 86400000 : 0)
    if (until > now) return Math.ceil((until - now) / 1000)
    this.minute.push(now)
    this.day.push(now)
    return 0
  }
  exhausted(now: number) {
    this.blockedUntil = Math.max(this.blockedUntil, now + 60000)
  }
}

