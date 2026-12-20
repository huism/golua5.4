-- p12_lifegame.lua — CLI-003 corpus: Conway's Game of Life simulation.
-- A real-world flavor program: a toroidal 12x12 board seeded with a
-- glider + blinker + a home-grown LCG scatter (numerical-recipes
-- constants, pure integer arithmetic — no math.random; the sequence is
-- identical on both implementations by construction). Exercises: nested
-- table grids, floor-modulo toroidal neighbor counting, generation loop
-- with population counts, string rendering.
-- Run: lua testdata/scripts/programs/p12_lifegame.lua
-- Deterministic differential corpus — exits 0.

local W, H, GENERATIONS = 12, 12, 20

local grid = {}
for y = 1, H do
  grid[y] = {}
  for x = 1, W do
    grid[y][x] = 0
  end
end

local function set(x, y, v)
  grid[((y - 1) % H) + 1][((x - 1) % W) + 1] = v
end

-- seed: glider (top-left) + blinker (middle)
set(2, 1, 1)
set(3, 2, 1)
set(1, 3, 1)
set(2, 3, 1)
set(3, 3, 1)
set(8, 8, 1)
set(9, 8, 1)
set(10, 8, 1)

-- LCG scatter: 12 extra cells (seed*1103515245 stays below 2^62 — no
-- integer wrap; the arithmetic is identical on both implementations)
local seed = 20261220
for i = 1, 12 do
  seed = (seed * 1103515245 + 12345) % 2147483648
  local x = seed % W + 1
  local y = (seed // W) % H + 1
  set(x, y, 1)
end

local function population()
  local pop = 0
  for y = 1, H do
    for x = 1, W do
      if grid[y][x] == 1 then
        pop = pop + 1
      end
    end
  end
  return pop
end

local function step()
  local next = {}
  for y = 1, H do
    next[y] = {}
    for x = 1, W do
      local n = 0
      for dy = -1, 1 do
        for dx = -1, 1 do
          if dx ~= 0 or dy ~= 0 then
            local ny = ((y + dy - 1) % H + H) % H + 1
            local nx = ((x + dx - 1) % W + W) % W + 1
            if grid[ny][nx] == 1 then
              n = n + 1
            end
          end
        end
      end
      if grid[y][x] == 1 then
        next[y][x] = (n == 2 or n == 3) and 1 or 0
      else
        next[y][x] = (n == 3) and 1 or 0
      end
    end
  end
  grid = next
end

print("initial population:", population())
for g = 1, GENERATIONS do
  step()
  print(string.format("gen %02d pop %03d", g, population()))
end

-- final board rendering
for y = 1, H do
  local row = {}
  for x = 1, W do
    row[x] = grid[y][x] == 1 and "#" or "."
  end
  print(table.concat(row))
end