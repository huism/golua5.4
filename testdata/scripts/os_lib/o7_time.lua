-- no-arg: current time (type only, value nondeterministic)
print(type(os.time()))
-- table form with fixed fields (local time -> time_t). Use UTC-safe round trip:
-- build a table, get time_t, format back with *t to see normalization
local t1 = os.time({year=2023, month=11, day=14, hour=22, min=13, sec=20})
print(type(t1))
-- isdst field: getboolfield -> -1 if absent; mktime resolves
local d = os.date("*t", t1)
print(d.year, d.month, d.day, d.hour, d.min, d.sec, d.isdst)
-- normalization: month overflow
local t2 = os.time({year=2023, month=13, day=1, hour=0, min=0, sec=0})
local d2 = os.date("*t", t2)
print(d2.year, d2.month, d2.day)
-- defaults: hour defaults 12, min/sec 0
local t3 = os.time({year=2023, month=1, day=1})
local d3 = os.date("*t", t3)
print(d3.hour, d3.min, d3.sec)
-- errors
print(pcall(os.time, {year=2023}))            -- month is required (getfield d=-1)
print(pcall(os.time, 42))                     -- not a table
print(pcall(os.time, {year="x", month=1, day=1, hour=0, min=0, sec=0}))  -- non-int field
-- isdst=false forces standard time. A TRUTHY isdst (e.g. the research capture's
-- isdst="x" -> getboolfield 1) diverges in DST zones: glibc's mktime forces the
-- DST offset while golua54's time.Date resolves DST from the location only
-- (registered deviation; golua54's natural value is pinned by a unit test). On
-- this no-DST host both agree, so the false arm stays in the battery.
print(pcall(os.time, {year=2023, month=1, day=1, hour=0, min=0, sec=0, isdst=false}))