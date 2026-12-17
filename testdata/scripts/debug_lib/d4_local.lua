local function f(x, y)
  local z = x + y
  print(debug.getlocal(1, 1))
  print(debug.getlocal(1, 2))
  print(debug.getlocal(1, 3))
  print(debug.getlocal(1, 9))
  debug.setlocal(1, 1, 100)
  print(x)
  return debug.getlocal(1, 3)
end
print(f(1, 2))
