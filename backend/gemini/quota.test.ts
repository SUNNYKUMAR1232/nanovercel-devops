import test from "node:test"
import assert from "node:assert/strict"
import {Quota} from "./quota.ts"

test("rolling windows count admitted requests only", () => {
  const q = new Quota(1, 2)
  assert.deepEqual([0, 0, 59999, 60000, 60001, 86400000].map(t => q.reserve(t)), [0,60,1,0,86340,0])
})
test("provider cooldown", () => {
  const q = new Quota(5, 20)
  q.exhausted(500)
  assert.equal(q.reserve(501), 60)
  assert.equal(q.reserve(60500), 0)
  assert.throws(() => new Quota(0, 1))
})
