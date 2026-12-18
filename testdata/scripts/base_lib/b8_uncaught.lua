-- STD-001 b8: the uncaught error channel — error() at the main chunk level
-- (no pcall). The official prints the decorated message plus the msghandler
-- traceback to stderr and exits 1; the differential compares the decorated
-- FIRST stderr line (the "<binary>: " prefix stripped) against golua54's
-- boundary error object. Differential-only: no stdout golden (the channel is
-- stderr/exit code, the d9_err shape).
error("x", 1)