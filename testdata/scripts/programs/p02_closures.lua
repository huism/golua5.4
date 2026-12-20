-- p02_closures.lua — CLI-003 corpus: closures and upvalues.
-- Exercises: function factories, independent vs shared upvalue state,
-- varargs closures with select, self-referencing recursive closures,
-- closures stored in tables, sort-free deterministic output.
-- Run: lua testdata/scripts/programs/p02_closures.lua
-- Deterministic differential corpus — exits 0.

-- independent per-factory-call state
local function counter()
  local count = 0
  return function()
    count = count + 1
    return count
  end
end

local c1, c2 = counter(), counter()
print("c1 first:", c1())
print("c1 second:", c1())
print("c2 independent:", c2())

-- shared state captured by two closures
local function shared()
  local state = { total = 0 }
  return {
    add = function(v) state.total = state.total + v end,
    get = function() return state.total end,
  }
end

local s = shared()
s.add(10)
s.add(32)
print("shared total:", s.get())

-- varargs closure: captures the argument list snapshot
local function summarizer(...)
  local n = select("#", ...)
  local sum = 0
  for i = 1, n do
    sum = sum + select(i, ...)
  end
  return function()
    return n, sum
  end
end

local n, sum = summarizer(1, 2, 3, 4, 5)()
print("varargs n:", n, "sum:", sum)

-- self-referencing recursive closure with a memo table
local function fibgen()
  local memo = {}
  local function fib(k)
    if k <= 2 then
      return 1
    end
    if memo[k] then
      return memo[k]
    end
    local v = fib(k - 1) + fib(k - 2)
    memo[k] = v
    return v
  end
  return fib
end

print("fib(20):", fibgen()(20))

-- closures in a table, invoked through the table (method-style upvalues)
local handlers = {}
local function register(name)
  handlers[name] = function(prefix)
    return prefix .. ":" .. name
  end
end
register("alpha")
register("beta")
print(handlers["alpha"]("[a]"))
print(handlers["beta"]("[b]"))