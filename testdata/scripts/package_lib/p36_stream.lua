-- p36: the official's reader-interleaving geometry for load (the KI-031
-- closure battery, captured 2026-12-18 BEFORE the incremental wiring).
-- Arms:
--   s1 well-behaved reader — the EOF call count (the official never calls
--      the reader again after the first nil: lzio.c zgetc/luaZ_fill);
--   s2 empty-string chunk — luaZ_fill maps size==0 to EOZ (lzio.c:31-32),
--      so "" is indistinguishable from nil (the program loads empty);
--   s3 parse error with text left in the chunk — the erroring token's
--      two-char check finds its peek byte in-buffer: no second reader call;
--   s4 a token split across chunks ("retur"+"n 1") — the stream
--      concatenates; the number's end-peek exhausts the chunk and the nil
--      fill ends the program (3 calls);
--   s5 a parse error at the chunk end with a never-nil reader — the peek
--      exhausts the chunk (one more fill runs), then the error stops the
--      reader (the p22 case-1 geometry, without p22's CLI-msghandler-
--      dependent case 2);
--   s6 a valid first chunk then a raise, under pcall — pcall's boundary
--      clears the inherited errfunc (the official lua_pcallk), so the
--      object is the bare decorated message on both sides (p22 case 2's
--      shape without the CLI msghandler's traceback, lua.c:135-165 — a
--      Phase 10 concern, KI-026 family).
local i = 0
local f, e = load(function()
  i = i + 1
  print("s1-call", i)
  if i == 1 then return "return 1" end
  return nil
end)
print("s1:", type(f), e, i)
print("s1-run:", f and f())

local j = 0
local f2, e2 = load(function()
  j = j + 1
  print("s2-call", j)
  if j == 1 then return "" end
  return "return 42"
end)
print("s2:", type(f2), e2, j)
print("s2-run:", f2 and f2())

local k = 0
local f3, e3 = load(function()
  k = k + 1
  print("s3-call", k)
  if k == 1 then return "x = = y" end
  return "return 1"
end)
print("s3:", f3, e3, k)

local n = 0
local f4, e4 = load(function()
  n = n + 1
  print("s4-call", n)
  if n == 1 then return "retur" end
  if n == 2 then return "n 1" end
  return nil
end)
print("s4:", type(f4), e4, n)
print("s4-run:", f4 and f4())

local m = 0
local f5, e5 = load(function()
  m = m + 1
  print("s5-call", m)
  if m == 1 then return "x = =" end
  return "return 1"
end)
print("s5:", f5, e5, m)

local j = 0
local ok6, f6, e6 = pcall(load, function()
  j = j + 1
  if j == 1 then return "return 42" end
  error("late")
end)
print("s6:", ok6, f6, e6, j)