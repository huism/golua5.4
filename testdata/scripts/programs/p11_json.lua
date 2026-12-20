-- p11_json.lua — CLI-003 corpus: a real-world mini JSON encoder/decoder.
-- A hand-written recursive-descent decoder + encoder (pure Lua string
-- scanning — no pattern-group tricks). Determinism rules (corpus):
-- objects encode with keys SORTED (pairs order never reaches the output),
-- string keys only (a total order for sort), ASCII escapes, numbers via
-- %d (integers) / %.14g (floats), no null inside arrays. Round-trip:
-- encode → decode → re-encode stability + scalar round-trips + malformed
-- inputs caught (ok-only prints).
-- Run: lua testdata/scripts/programs/p11_json.lua
-- Deterministic differential corpus — exits 0.

-- ---------------------------------------------------------------- encode

local escape_map = {
  ["\""] = "\\\"",
  ["\\"] = "\\\\",
  ["\b"] = "\\b",
  ["\f"] = "\\f",
  ["\n"] = "\\n",
  ["\r"] = "\\r",
  ["\t"] = "\\t",
}

local function escape_string(s)
  return (s:gsub('[%c"\\]', function(c)
    local esc = escape_map[c]
    if esc then
      return esc
    end
    return string.format("\\u%04x", c:byte())
  end))
end

local function is_array(t)
  local n = #t
  if n == 0 then
    return false -- empty table: the object ("{}") policy
  end
  for i = 1, n do
    if t[i] == nil then
      return false -- hole: object path (corpus rule: arrays have none)
    end
  end
  return true
end

local function encode(v)
  if v == nil then
    return "null"
  end
  local tv = type(v)
  if tv == "boolean" then
    return tostring(v)
  elseif tv == "number" then
    if math.type(v) == "integer" then
      return string.format("%d", v)
    end
    return string.format("%.14g", v)
  elseif tv == "string" then
    return "\"" .. escape_string(v) .. "\""
  elseif tv == "table" then
    if is_array(v) then
      local parts = {}
      for i = 1, #v do
        parts[i] = encode(v[i])
      end
      return "[" .. table.concat(parts, ",") .. "]"
    end
    local keys = {}
    for k in pairs(v) do
      keys[#keys + 1] = k
    end
    table.sort(keys) -- corpus rule: string keys only (total order)
    local parts = {}
    for _, k in ipairs(keys) do
      parts[#parts + 1] = "\"" .. escape_string(k) .. "\":" .. encode(v[k])
    end
    return "{" .. table.concat(parts, ",") .. "}"
  end
  error("cannot encode type " .. tv, 0)
end

-- ---------------------------------------------------------------- decode

local function skip_ws(s, pos)
  local _, endpos = s:find("^[ \t\r\n]+", pos)
  if endpos then
    return endpos + 1
  end
  return pos
end

local function parse_string(s, pos)
  -- pos points at the opening quote
  local i = pos + 1
  local parts = {}
  while true do
    local c = s:sub(i, i)
    if c == '"' then
      break
    elseif c == "\\" then
      local e = s:sub(i + 1, i + 1)
      if e == "n" then
        parts[#parts + 1] = "\n"
      elseif e == "t" then
        parts[#parts + 1] = "\t"
      elseif e == "r" then
        parts[#parts + 1] = "\r"
      elseif e == "b" then
        parts[#parts + 1] = "\b"
      elseif e == "f" then
        parts[#parts + 1] = "\f"
      elseif e == "\"" or e == "\\" or e == "/" then
        parts[#parts + 1] = e
      elseif e == "u" then
        local cp = tonumber(s:sub(i + 2, i + 5), 16)
        if not cp or cp > 127 then
          error("only ASCII \\u escapes supported", 0)
        end
        parts[#parts + 1] = string.char(cp)
        i = i + 4
      else
        error("bad escape", 0)
      end
      i = i + 2
    elseif c == "" then
      error("unterminated string", 0)
    else
      parts[#parts + 1] = c
      i = i + 1
    end
  end
  return table.concat(parts), i + 1
end

local function parse_number(s, pos)
  -- JSON number: -? digits (.digits)? ([eE][+-]?digits)? — manual scan
  local n = #s
  local i = pos
  if s:sub(i, i) == "-" then
    i = i + 1
  end
  local int_start = i
  while i <= n and s:sub(i, i) >= "0" and s:sub(i, i) <= "9" do
    i = i + 1
  end
  if i == int_start then
    error("malformed number", 0)
  end
  if s:sub(i, i) == "." then
    i = i + 1
    local frac = i
    while i <= n and s:sub(i, i) >= "0" and s:sub(i, i) <= "9" do
      i = i + 1
    end
    if i == frac then
      error("malformed number", 0)
    end
  end
  local c = s:sub(i, i)
  if c == "e" or c == "E" then
    i = i + 1
    if s:sub(i, i) == "+" or s:sub(i, i) == "-" then
      i = i + 1
    end
    local exp = i
    while i <= n and s:sub(i, i) >= "0" and s:sub(i, i) <= "9" do
      i = i + 1
    end
    if i == exp then
      error("malformed number", 0)
    end
  end
  local v = tonumber(s:sub(pos, i - 1))
  if not v then
    error("malformed number", 0)
  end
  return v, i
end

local parse_value

local function parse_object(s, pos)
  -- pos points at '{'
  local obj = {}
  pos = skip_ws(s, pos + 1)
  if s:sub(pos, pos) == "}" then
    return obj, pos + 1
  end
  while true do
    pos = skip_ws(s, pos)
    if s:sub(pos, pos) ~= "\"" then
      error("expected string key", 0)
    end
    local key, npos = parse_string(s, pos)
    pos = skip_ws(s, npos)
    if s:sub(pos, pos) ~= ":" then
      error("expected ':'", 0)
    end
    local val, vpos = parse_value(s, pos + 1)
    obj[key] = val
    pos = skip_ws(s, vpos)
    local c = s:sub(pos, pos)
    if c == "," then
      pos = pos + 1
    elseif c == "}" then
      return obj, pos + 1
    else
      error("expected ',' or '}'", 0)
    end
  end
end

local function parse_array(s, pos)
  -- pos points at '['
  local arr = {}
  pos = skip_ws(s, pos + 1)
  if s:sub(pos, pos) == "]" then
    return arr, pos + 1
  end
  while true do
    local val, npos = parse_value(s, pos)
    arr[#arr + 1] = val
    pos = skip_ws(s, npos)
    local c = s:sub(pos, pos)
    if c == "," then
      pos = pos + 1
    elseif c == "]" then
      return arr, pos + 1
    else
      error("expected ',' or ']'", 0)
    end
  end
end

parse_value = function(s, pos)
  pos = skip_ws(s, pos)
  local c = s:sub(pos, pos)
  if c == "{" then
    return parse_object(s, pos)
  elseif c == "[" then
    return parse_array(s, pos)
  elseif c == "\"" then
    return parse_string(s, pos)
  elseif s:sub(pos, pos + 3) == "true" then
    return true, pos + 4
  elseif s:sub(pos, pos + 4) == "false" then
    return false, pos + 5
  elseif s:sub(pos, pos + 3) == "null" then
    return nil, pos + 4
  elseif c == "-" or (c >= "0" and c <= "9") then
    return parse_number(s, pos)
  end
  error("unexpected token at " .. pos, 0)
end

local function decode(s)
  local v, pos = parse_value(s, 1)
  pos = skip_ws(s, pos)
  if pos ~= #s + 1 then
    error("trailing data", 0)
  end
  return v
end

-- ------------------------------------------------------------------ main

local sample = {
  name = "golua54",
  target = "Lua 5.4",
  count = 42,
  ratio = 0.5,
  flag = false,
  plugins = { "lexer", "parser", "vm" },
  nested = { a = { 1, 2 }, b = true },
}

local encoded = encode(sample)
print("encoded:", encoded)

local decoded = decode(encoded)
print("name:", decoded.name)
print("target:", decoded.target)
print("plugins:", table.concat(decoded.plugins, "/"))
print("count:", decoded.count, "ratio:", decoded.ratio, "flag:", tostring(decoded.flag))
print("nested a:", table.concat(decoded.nested.a, ","), "b:", tostring(decoded.nested.b))
print("stable re-encode:", encode(decoded) == encoded)

-- scalar round-trips through encode/decode
local scalars = { true, false, 0, -7, 3.5, "str\"ing", "", "multi word" }
for _, v in ipairs(scalars) do
  local e = encode(v)
  local d = decode(e)
  print(type(v), e, tostring(d))
end

-- malformed inputs: caught (ok-only prints — messages are internal)
print("malformed caught:", not pcall(decode, '{"unclosed": 1'))
print("trailing caught:", not pcall(decode, "1 2"))
print("empty caught:", not pcall(decode, ""))