-- m09: the RNG upvalue structure (KI-030 closure) — math.random/randomseed
-- carry the shared RanState userdata as upvalue 1 (official setrandfunc:
-- lua_newuserdatauv + luaL_setfuncs(randfuncs, 1), lmathlib.c:653-659). The
-- debug family observes it: (name, value) results with the "" VCCL name,
-- per-closure upvalueid slots, plain-value setupvalue semantics.
local f = math.random
local name, ud = debug.getupvalue(f, 1)
print("#" .. name, type(ud), getmetatable(ud))
print(select("#", debug.getupvalue(f, 1)))
print(debug.getupvalue(f, 1) == debug.getupvalue(math.randomseed, 1))
print(type(debug.upvalueid(f, 1)))
print(debug.upvalueid(f, 1) == debug.upvalueid(f, 1))
print(debug.upvalueid(f, 1) == debug.upvalueid(math.randomseed, 1))
print(select("#", debug.getupvalue(f, 2)))
print(debug.upvalueid(f, 2))
print(debug.getinfo(f, "u").nups)
print(pcall(debug.getuservalue, ud))
print(pcall(debug.upvaluejoin, f, 1, math.randomseed, 1))
print(pcall(debug.setupvalue, f, 2, 42))
print("[" .. debug.setupvalue(f, 1, 42) .. "]")
local n2, v2 = debug.getupvalue(f, 1)
print("#" .. n2, type(v2))
