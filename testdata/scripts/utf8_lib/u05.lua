-- u05: utf8.codes — iterator protocol, generic for, mid-iteration errors,
-- control coercion. Derived from the official probes u06/u09
-- (/tmp/std005p, 2026-12-16); golden captured from the official 5.4.9
-- reference BEFORE the golua54 implementation ran. Function VALUES are
-- never printed (the official renders them as pointer addresses); the
-- protocol is probed through type()/select("#") and direct calls instead.
local function show(...)
  local n = select("#", ...)
  local parts = {}
  for i = 1, n do
    local v = select(i, ...)
    if type(v) == "string" then
      local b = {}
      for j = 1, #v do b[j] = string.byte(v, j) end
      parts[i] = "str[" .. table.concat(b, ",") .. "]"
    else
      parts[i] = tostring(v)
    end
  end
  print(table.concat(parts, "\t"))
end

-- Generic for over a mixed-width string: positions are byte offsets of
-- character starts.
for k, v in utf8.codes("až€中") do show(k, v) end
-- The empty string iterates zero times.
local cnt = 0
for k, v in utf8.codes("") do cnt = cnt + 1 end
show("empty cnt", cnt)
-- A non-string first argument coerces through checkstring.
for k, v in utf8.codes(42) do show(k, v) end
-- Call-time errors (C-boundary shapes: argcheck decorated with the name).
show(pcall(utf8.codes, "\x80abc"))
show(pcall(utf8.codes, true))
-- Mid-iteration errors: the bare message decorated with the for-statement
-- line (TFORCALL attribution gate). Iterations before the failure print.
show(pcall(function() for k, v in utf8.codes("ab\xC2\x41") do show(k, v) end end))
-- A truncated lead: the call succeeds, the first iterator call fails.
show(pcall(function() for k, v in utf8.codes("\xC2") do end end))
-- lax selection through the second argument (any truthy value; 0 is
-- truthy in Lua, false is not). The surrogate decodes lax (55296) and
-- fails strict (invalid UTF-8 code, decorated with the for-statement line).
for k, v in utf8.codes("\xED\xA0\x80", true) do show(k, v) end
for k, v in utf8.codes("\xED\xA0\x80", 0) do show(k, v) end
show(pcall(function() for k, v in utf8.codes("\xED\xA0\x80", false) do show(k, v) end end))
-- lax over the >U+10FFFF four-byte form.
for k, v in utf8.codes("\xF4\x90\x80\x80", true) do show(k, v) end
-- Protocol shape: codes returns (iterator, string, initial control 0).
show(type(select(1, utf8.codes("abc"))), select("#", utf8.codes("abc")))
-- Manual protocol: the iterator is called as f(s, control) and returns
-- (nextPos, code), or nothing at the end.
local f, s, n = utf8.codes("abc")
show(f(s, n))
show(f(s, 1))
show(f(s, 3))
show(select("#", f(s, 3)))
show(select("#", f(s, -5)))
show(select("#", pcall(f, "\x80", 0)))
show(pcall(f, "\x80", 0))
-- Control coercion (lua_tointeger semantics: a failed conversion reads 0
-- and restarts the walk; integral strings coerce).
local it = select(1, utf8.codes("abc"))
show(it("abc", "2"))
show(it("abc", "3.5"))
show(it("abc", 3.5))
show(it("abc", -2.5))
show(select("#", it("abc", true)))
show(select("#", it("abc")))
show(select("#", it("abc", nil)))
-- The iterator's checkstring name at the C boundary is "?". The Lua-frame
-- channel prints the call-site binding name instead — reproducible since
-- VM-010 (KI-028(4) corpus unlocked; pinned in err1.lua's (D) segment and
-- the argname battery n09/n01 arms).
show(pcall(it, true, 0))