-- p07_errors.lua — CLI-003 corpus: error-handling channels.
-- Exercises: error levels (0 = undecorated), level-1 decoration probed by
-- content (never printed verbatim — decoration is chunkname-dependent,
-- the corpus rule), table error objects passing through, xpcall with a
-- transforming handler, an erroring handler ("error in error handling"
-- shape — ok-only print), nested pcall, argument and multi-result flow.
-- Run: lua testdata/scripts/programs/p07_errors.lua
-- Deterministic differential corpus — exits 0.

-- level 0: undecorated, passes through verbatim
local ok1, e1 = pcall(function() error("level-0", 0) end)
print("level0:", ok1, e1)

-- level 1 (default): decorated at raise time — probe the content, print
-- only chunkname-independent facts
local ok2, e2 = pcall(function() error("level-1") end)
print("level1 caught:", ok2, type(e2), e2:find("level%-1") ~= nil)

-- a table error object passes through as-is (no tostring — addresses)
local ok3, e3 = pcall(function() error({ code = 42 }, 0) end)
print("table object:", ok3, type(e3), e3.code)

-- xpcall with a handler that transforms the message
local ok4, e4 = xpcall(function() error("handler-test", 0) end, function(msg)
  return "handled:" .. msg
end)
print("xpcall handler:", ok4, e4)

-- an error inside the handler: the official "error in error handling"
-- shape — ok-only print
local ok5 = xpcall(function() error("x", 0) end, function() error("handler-fail", 0) end)
print("handler error:", ok5)

-- nested pcall: the inner error is caught, the outer body continues
local ok6 = pcall(function()
  local inner_ok = pcall(function() error("inner", 0) end)
  print("inner caught:", inner_ok)
  error("outer", 0)
end)
print("outer caught:", ok6)

-- pcall argument flow
local ok7, v7 = pcall(function(a, b) return a + b end, 39, 3)
print("args flow:", ok7, v7)

-- multiple results through pcall (first result = the ok boolean)
local ok8, r1, r2 = pcall(function() return 1, 2, 3 end)
print("multi results:", ok8, r1, r2)