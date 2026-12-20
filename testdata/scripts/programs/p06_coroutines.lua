-- p06_coroutines.lua — CLI-003 corpus: coroutine pipeline + status vocabulary.
-- Exercises: create/resume/yield round trips, a producer-consumer loop,
-- status strings (suspended/dead), close (incl. closing a dead coroutine),
-- isyieldable contexts, multi-value yields, resume args at the yield point,
-- the error channel inside a coroutine and dead-resume (ok-only prints —
-- decorated messages are chunkname-dependent, the corpus rule).
-- Run: lua testdata/scripts/programs/p06_coroutines.lua
-- Deterministic differential corpus — exits 0.

-- producer/consumer: the producer yields squares, the consumer collects
local function producer(limit)
  return coroutine.create(function()
    for i = 1, limit do
      coroutine.yield(i * i)
    end
  end)
end

local co = producer(5)
local results = {}
while true do
  local ok, val = coroutine.resume(co)
  if not ok or val == nil then
    break -- body finished (resume returns ok with no values) or failed
  end
  results[#results + 1] = val
end
print("squares:", table.concat(results, " "))

-- status vocabulary + close
local co2 = coroutine.create(function()
  coroutine.yield("x")
end)
print("status suspended:", coroutine.status(co2))
coroutine.resume(co2)
print("status after finish:", coroutine.status(co2))

local co3 = coroutine.create(function()
  coroutine.yield()
end)
coroutine.resume(co3)
print("status alive:", coroutine.status(co3))
coroutine.close(co3)
print("status closed:", coroutine.status(co3))
print("close dead again:", coroutine.close(co3))

-- isyieldable contexts
print("isyieldable in main:", coroutine.isyieldable())
local co4 = coroutine.create(function()
  print("isyieldable inside:", coroutine.isyieldable())
end)
coroutine.resume(co4)

-- multi-value flow: first resume args reach the body; later resumes
-- reach the yield point
local co5 = coroutine.create(function(x, y)
  local ack = coroutine.yield(x + 1)
  print("ack:", tostring(ack), y)
  coroutine.yield("mid")
end)
local ok1, v1 = coroutine.resume(co5, 10, 20)
print("resume1:", ok1, v1)
local ok2, v2 = coroutine.resume(co5, "ack-value")
print("resume2:", ok2, v2)
local ok3, v3 = coroutine.resume(co5)
print("resume3:", ok3, tostring(v3))
print("status co5:", coroutine.status(co5))

-- error inside the coroutine: ok-only print (the message carries a
-- chunkname decoration — printing it would break artifact round-trips)
local co6 = coroutine.create(function()
  error("co-fail")
end)
local ok6 = coroutine.resume(co6)
print("coroutine error caught:", ok6)

-- resuming a dead coroutine: ok-only print
local ok7 = coroutine.resume(co6)
print("resume dead:", ok7)