-- basic token soup: identifiers, keywords, operators, punctuation
local x, y = 1, "two"
if x < y and x ~= y or not true then
  y = x // 2 + 3 % 4 ^ -5 .. "s" .. ...
elseif x <= y then
  y = 1 << 2 >> 3 & 4 | 5 ~ 6
end
::top::
for i = 1, 10, 2 do
  goto continue
  ::continue::
end
while true do break end
repeat x = x - 1 until x <= 0
function f(a, ...) return a, ... end
return f{1, 2; 3}[x.y.z]
