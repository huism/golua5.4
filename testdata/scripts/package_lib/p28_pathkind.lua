package.path = true
print(pcall(require, "x"))
package.path = "./?.lua;"
package.cpath = {}
print(pcall(require, "x"))
