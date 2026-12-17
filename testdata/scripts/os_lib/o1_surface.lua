local names = {"clock","date","difftime","execute","exit","getenv","remove","rename","setlocale","time","tmpname"}
for _, n in ipairs(names) do print(n, type(os[n])) end
print("extra:", os.foo, os.notalso)
-- registration order probe: iterate via a table built from os (order not guaranteed, but names set is)
