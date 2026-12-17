-- find where os.date starts erroring (glibc tm_year is int32)
for _, t in ipairs({6e16, 6.5e16, 6.8e16, 7e16, 1e17, 2^40, 2^50}) do
  local ok, r = pcall(os.date, "!%Y", math.floor(t))
  print(string.format("%.4g", t), ok, ok and r or r)
end
-- negative
for _, t in ipairs({-6e16, -7e16, -1e17}) do
  local ok, r = pcall(os.date, "!%Y", math.floor(t))
  print(string.format("%.4g", t), ok, ok and r or r)
end
