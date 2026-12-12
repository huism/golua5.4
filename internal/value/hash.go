package value

import "hash/maphash"

// hashSeed is the per-process seed for string hashing. Official Lua seeds
// its hash per-state; the concrete hash values are not observable from Lua
// (table iteration order is unspecified), so any well-distributed hash is
// compatible. maphash gives a fast, well-mixed 64-bit hash without unsafe.
var hashSeed = maphash.MakeSeed()

// hashString returns the 64-bit content hash of s.
func hashString(s string) uint64 {
	return maphash.String(hashSeed, s)
}
