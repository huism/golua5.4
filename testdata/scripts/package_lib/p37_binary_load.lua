-- p37_binary_load.lua — BC-004 battery: loading + executing binary chunks.
--
-- Fixtures (all official 5.4.9 products, md5-pinned in the Go wiring):
--   t1luac.bin/t2luac.bin/t4luac.bin/t5luac.bin/t6luac.bin
--               copies of the official t1/t2/t4/t5/t6 luac captures
--   t7env.bin   official luac over "return x" (global read -> _ENV upvalue)
--
-- The official load() accepts only a string or a function reader
-- (lbaselib.c:386-403: lua_tolstring(arg1) dispatch, else
-- luaL_checktype(L, 1, LUA_TFUNCTION) — a file handle raises "bad argument
-- #1 to 'load' (function expected, got FILE*)", verified against the
-- reference build), so every reader arm here is a function reader. All
-- stdout is deterministic: no function values are printed.

-- 1. loadfile + execute (the t1 capture: "return 1")
local f = assert(loadfile("t1luac.bin"))
print(f())

-- 2. function reader + explicit '@' chunkname (the t4 capture: f(41) == 42)
local fh = assert(io.open("t4luac.bin", "rb"))
local t4data = fh:read("a")
fh:close()
local sent = false
local g = assert(load(function()
  if sent then return nil end
  sent = true
  return t4data
end, "@t4luac.bin"))
print(g())

-- 3. mode 't' rejects binary (bare checkmode message, ldo.c:1009-1015:
-- strchr membership, no chunkname decoration)
local h, e = loadfile("t1luac.bin", "t")
print(h, e)

-- 4. mode 'tb': strchr membership accepts binary for either kind
print(type(assert(loadfile("t1luac.bin", "tb"))))

-- 5. text chunk with mode 'b' rejects
local m, n = load("return 1", "text", "b")
print(m, n)

-- 6. corrupted inline chunk; the '=bad' chunkname normalizes to "bad"
-- (lundump.c:312-318), version byte 0x00 != 0x54 -> version mismatch
local bad = string.char(0x1b, 0x4c, 0x75, 0x61, 0x00) .. "junkjunk"
local q, s = load(bad, "=bad")
print(q, s)

-- 7. function reader truncated mid-header (20 of 81 bytes); the reader
-- path's default chunkname "=(load)" normalizes to "(load)"
local fh2 = assert(io.open("t1luac.bin", "rb"))
local t1data = fh2:read("a")
fh2:close()
local sent2 = false
local v, w = load(function()
  if sent2 then return nil end
  sent2 = true
  return t1data:sub(1, 20)
end)
print(v, w)

-- 8. string path with no chunkname: the default IS the source text itself
-- (lbaselib.c:395 luaL_optstring(L, 2, s)); binary data normalizes to
-- "binary string" (lundump.c:315-316)
local z, zz = load(t1data:sub(1, 20))
print(z, zz)

-- 9. custom env binding: the official-compiled "return x" reads its global
-- through the _ENV upvalue, bound to the load() env argument (load_aux /
-- lapi.c:1098-1103 slot-0 binding)
local fh3 = assert(io.open("t7env.bin", "rb"))
local envdata = fh3:read("a")
fh3:close()
local env = {x = 99}
local sent3 = false
local k = assert(load(function()
  if sent3 then return nil end
  sent3 = true
  return envdata
end, "@t7env.bin", "bt", env))
print(k())

-- 10. t2 capture: multiple returns incl. a string-library global read
-- (string.rep through the _ENV-bound globals)
local fh4 = assert(io.open("t2luac.bin", "rb"))
local t2data = fh4:read("a")
fh4:close()
local sent4 = false
local p = assert(load(function()
  if sent4 then return nil end
  sent4 = true
  return t2data
end, "@t2luac.bin"))
print(p())

-- 11. t5 capture: the body prints 1..3, then returns a closure over the
-- captured local x (calling it yields 7)
local fh5 = assert(io.open("t5luac.bin", "rb"))
local t5data = fh5:read("a")
fh5:close()
local sent5 = false
local q = assert(load(function()
  if sent5 then return nil end
  sent5 = true
  return t5data
end, "@t5luac.bin"))
local c = q()
print(c())

-- 12. t6 capture: returns two closures (big, var); big() == 1 and
-- var(1,2,3) == 3 through select("#", ...)
local fh6 = assert(io.open("t6luac.bin", "rb"))
local t6data = fh6:read("a")
fh6:close()
local sent6 = false
local r = assert(load(function()
  if sent6 then return nil end
  sent6 = true
  return t6data
end, "@t6luac.bin"))
local big, var = r()
print(big(), var(1, 2, 3))