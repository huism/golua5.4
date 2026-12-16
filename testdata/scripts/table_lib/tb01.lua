-- tb01: table.concat battery (ltablib.c tconcat/addfield)
-- harness-safe syntax only; errors via pcall+print (decoration = chunk line).
print(table.concat({1, 2, 3}))
print(table.concat({"a", "b", "c"}, ", "))
print(table.concat({}, ","))
print(table.concat({10, 20, 30}, "-", 2))
print(table.concat({10, 20, 30}, "-", 2, 2))
print(table.concat({10, 20, 30}, "-", 3, 1))
print(table.concat({10, 20, 30}, "-", 1, 0))
print(table.concat({10, 20, 30}, nil, 1, 3))
print(table.concat({10, 20, 30}, 1, 1, 3))
print(table.concat({1.5, 2.0, 3}, ","))
print(table.concat({-0.0}, ","))
print(table.concat({1e100}, ","))
-- extra args beyond 4 are ignored (args 3/4 are consumed as i/last)
print(table.concat({1, 2, 3}, ",", 1, 3, "x", 99))
-- number sep with NUL byte: %q pins bytes
print(string.format("%q", table.concat({"a", "b"}, "\0")))
-- non-string elements: typename at index
print(pcall(table.concat, {1, true, "x"}, ","))
print(pcall(table.concat, {"a", {}, "c"}, ","))
print(pcall(table.concat, {print}, ","))
print(pcall(table.concat, {1, 2, print}, ","))
-- nil element inside #t
print(pcall(table.concat, {nil, 2}, ","))
-- i beyond #t: addfield hits nil
print(pcall(table.concat, {1, 2, 3}, ",", 1, 5))
print(pcall(table.concat, {1, 2, 3}, ",", 0, 3))
-- duck typing: __index function + __len function
local d = setmetatable({}, {
  __index = function(_, k) return "v" .. k end,
  __len = function() return 3 end,
})
print(table.concat(d, ","))
-- duck: __index returning numbers (coercion)
local d2 = setmetatable({}, {
  __index = function(_, k) return k end,
  __len = function() return 3 end,
})
print(table.concat(d2, "-"))
-- duck: __index chain TABLE miss -> nil element -> invalid value (nil)
local d3 = setmetatable({}, {__index = {}, __len = function() return 1 end})
print(pcall(table.concat, d3, ","))
-- string duck: checktab passes (string mt has __index); #s = 5; geti -> chain
print(pcall(table.concat, "hello", "-"))
-- non-table without metatable
print(pcall(table.concat, 42))
print(pcall(table.concat, nil))
print(pcall(table.concat, true))
-- sep is optlstring: number coerces, boolean fails
print(pcall(table.concat, {"a"}, true))
-- last explicit beyond #t with i < last: stops at first nil
print(pcall(table.concat, {1, 2}, ",", 1, 4))
-- empty range with i == last == 0: t[0]
print(pcall(table.concat, {[0] = "z"}, ",", 0, 0))
local t0 = {[0] = "z"}
print(table.concat(t0, ",", 0, 0))