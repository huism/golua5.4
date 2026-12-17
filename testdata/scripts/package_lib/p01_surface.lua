print(type(package), type(require))
print(package.config)
print(package.path)
print(package.cpath)
print(type(package.loaded), type(package.preload), type(package.searchers))
print(#package.searchers)
for i, s in ipairs(package.searchers) do print(i, type(s)) end
