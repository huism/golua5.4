local function deep(n)
  if n > 0 then return deep(n - 1) end
  return debug.traceback("bottom")
end
print(deep(2))
print("---")
print(debug.traceback())
