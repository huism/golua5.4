local a = [[]]
local b = [[abc]]
local c = [==[a]=]b]==]
local d = [====[x]====]
local e = [[
leading newline skipped]]
local f = [[multi
line]]
return a..b..c..d..e..f
