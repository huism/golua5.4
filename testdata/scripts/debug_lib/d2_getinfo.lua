local function target(a, b, ...)
  local x = a + b
  return x
end
local info = debug.getinfo(target, "nSul")
print(info.what)
print(info.linedefined)
print(info.lastlinedefined > info.linedefined)
print(info.nparams)
print(info.isvararg)
print(info.nups)
print(type(info.source), type(info.short_src))
print(info.name, info.namewhat)
print(type(info.func))
