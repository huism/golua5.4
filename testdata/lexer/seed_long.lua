-- long strings and comments
local a = [[]]
local b = [[abc]]
local c = [==[a]=]b]==]
local d = [====[x]====]
local e = [[
leading newline skipped
a
bc
d
e]]
--[[ short-looking
but long comment
--[==[nested]=]level]==]
local f = [[[]]] .. []=[x]=]
