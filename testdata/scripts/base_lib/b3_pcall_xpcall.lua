-- STD-001 b3: pcall/xpcall argument checks (the official checkany/checktype
-- vocabulary) + the result flow (success values, caught errors, the xpcall
-- handler receiving the decorated error object). A check raised by a C
-- function called directly from pcall has a C caller frame -> "" decoration;
-- an error raised inside a Lua callee decorates with the callee's line.
print(pcall(pcall))                          -- value expected (bare)
print(pcall(xpcall, function() end, 42))     -- function expected, got number (bare)
print(pcall(xpcall, function() end))         -- function expected, got no value (bare)
print(pcall(function() return 42 end))       -- true  42
local function raiser() error("boom") end
print(pcall(raiser))                         -- false  b3:LINE: boom
print(xpcall(function() return 7 end, function(e) return "h:" .. e end))
print(xpcall(raiser, function(e) return "handled:" .. e end))