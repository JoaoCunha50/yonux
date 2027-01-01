local function load_optional(path)
	local file, err, errno = io.open(path, "r")
	if not file then
		if errno ~= 2 then -- ENOENT: the optional file does not exist.
			io.stderr:write("yonux: failed to open ", path, ": ", tostring(err), "\n")
		end
		return
	end
	file:close()

	local ok, load_err = pcall(dofile, path)
	if not ok then
		io.stderr:write("yonux: failed to load ", path, ": ", tostring(load_err), "\n")
	end
end

require("modules.env")
require("modules.monitors")
require("modules.input")
require("modules.layer_focus")
require("modules.misc")
require("modules.decoration")
require("modules.animations")
require("modules.binds")
require("modules.resize")
require("modules.special")
require("modules.window_rules")
require("modules.autostart")

local paths = require("modules.paths")

load_optional(paths.settings)
load_optional(paths.hypr_preferences .. "/user.lua")
load_optional(paths.hypr .. "/user.lua")
