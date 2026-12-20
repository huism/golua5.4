-- p09_const_close.lua — CLI-003 corpus: <const> locals + <close> variables.
-- Exercises: the const read binding, LIFO close ordering across nested
-- blocks, __close firing at block end, an erroring __close propagating at
-- block end (level-0 message, caught). (<const> on for-loop control
-- variables is a syntax error in 5.4 — verified on both implementations,
-- probe 2026-12-20 — so it is not exercised here.)
-- Run: lua testdata/scripts/programs/p09_const_close.lua
-- Deterministic differential corpus — exits 0.

local order = {}

local function closeable(name)
  return setmetatable({ name = name }, {
    __close = function(self)
      order[#order + 1] = self.name
    end,
  })
end

-- const local: the read binding (reassignment is a compile error — not
-- exercisable inside a program that must compile; the read semantics are)
do
  local LIMIT <const> = 5
  local acc = 0
  for i = 1, LIMIT do
    acc = acc + i
  end
  print("const LIMIT:", LIMIT, "acc:", acc)
end

-- LIFO close ordering across nested blocks
do
  local a <close> = closeable("a")
  local b <close> = closeable("b")
  do
    local c <close> = closeable("c")
    order[#order + 1] = "body"
  end -- c closes here
  order[#order + 1] = "after-inner"
end -- then b, then a
print("close order:", table.concat(order, " "))

-- an error inside __close propagates at block end (caught here)
local ok = pcall(function()
  do
    local bad <close> = setmetatable({}, {
      __close = function() error("close-fail", 0) end,
    })
    order[#order + 1] = "inner-body"
  end
end)
print("close error caught:", ok)
print("order final:", table.concat(order, " "))