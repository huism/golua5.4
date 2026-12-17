local function outer(a)
  local b = a + 1
  local i1 = debug.getinfo(1, "nSlu")
  print("L1", i1.what, i1.name, i1.namewhat, i1.nparams, i1.isvararg, i1.currentline > 0)
  local i2 = debug.getinfo(2, "n")
  print("L2", i2.name, i2.namewhat)
  return b
end
print(outer(10))
