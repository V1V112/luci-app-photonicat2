local script = "luci-app-photonicat2/root/usr/libexec/rpcd/photonicat2"
local board, payload, reply, packet = 'ariaboard,photonicat2'
local manager, display = 'pcat-manager', 'pcat2-display-mini'
local config = { [manager] = { enabled = '0' }, [display] = { enabled = '1' } }
local running = { [manager] = false, [display] = true }
local lockMode, serviceStatus, pmuUp, displayUp = 'ok', true, true, true
local restarts, logs = 0, {}
local managedSettingsVersion, hasDimmerStatus = 3, true
local cellularSignal
local previewFrame = '\137PNG\r\n\26\nIEND\174B\096\130'
local power = { ['battery-voltage'] = 8390, ['charge-percentage'] = 10000 }
local limit = 80

package.preload['luci.jsonc'] = function()
	return {
		stringify = function(data)
			if data.command then packet = data; return data.command end
			reply = data
			return '{}'
		end,
		parse = function(raw)
			if raw == 'request' then return payload end
			if raw == 'event' then return { command = 'button' } end
			if raw == 'brightness' then return { status = 'ok', max_brightness = 100 } end
			if raw == 'display-status' then
				if not hasDimmerStatus then return { status = 'ok' } end
				return { status = 'ok', max_brightness = 100, cellular_signal = cellularSignal,
					dimmer = { power = 'dc', activeSeconds = 180, batterySeconds = 30, dcSeconds = 180 } }
			end
			if raw == 'page' then return { status = 'page change triggered' } end
			if raw ~= 'reply' then return nil end
			local result = { command = packet.command, code = 0 }
			if packet.command == 'pmu-status' then
				for key, value in pairs(power) do result[key] = value end
			elseif packet.command == 'charge-threshold-get' then
				result.value = limit
			elseif packet.command == 'charge-threshold-set' then
				limit = packet.value
			end
			return result
		end
	}
end

package.preload['nixio'] = function()
	return {
		const = { EACCES = 13 },
		bin = { b64encode = function(data) assert(data == previewFrame); return 'encoded' end },
		gettimeofday = function() return 1000, 0 end,
		poll_flags = function(flag) assert(flag == 'in'); return 1 end,
		poll = function(_, timeout) assert(timeout > 0 and timeout <= 2000); return pmuUp end,
		openlog = function(tag) assert(tag == 'luci-photonicat2') end,
		syslog = function(level, message) assert(level == 'err'); logs[#logs + 1] = message end,
		open = function(filename, flags, mode)
			assert(filename == '/var/lock/luci-photonicat2.lock')
			-- nixio accepts octal digits as a number, or POSIX permission text.
			assert(flags == 'a' and mode == 'rw-------', 'invalid nixio lock permissions')
			if lockMode == 'broken' then return nil, 2, 'No such file or directory' end
			return {
				lock = function(_, action, size)
					assert(action == 'tlock' and size == 0)
					return lockMode ~= 'busy'
				end,
				close = function() end
			}
		end,
		socket = function(domain, kind)
			assert(domain == 'unix' and kind == 'stream')
			local chunks = { 'event\0re', 'ply\0' }
			return {
				setopt = function() return true end,
				connect = function(_, path) assert(path == '/tmp/pcat-manager.sock'); return true end,
				send = function(_, wire) assert(wire == packet.command .. '\0'); return #wire end,
				recv = function() return table.remove(chunks, 1) end,
				close = function() end
			}
		end
	}
end

package.preload['uci'] = function()
	return { cursor = function()
		return {
			get = function(_, name, _, key) return config[name][key] end,
			set = function(_, name, _, key, value) config[name][key] = value; return true end,
			delete = function(_, name, _, key) config[name][key] = nil; return true end,
			commit = function() return true end
		}
	end }
end

package.preload['ubus'] = function()
	return { connect = function(_, timeout)
		assert(timeout == 2)
		if not serviceStatus then return nil end
		return { call = function(_, object, method, data)
			assert(object == 'service' and method == 'list')
			if not running[data.name] then return {} end
			return { [data.name] = { instances = { main = { running = true } } } }
		end }
	end }
end

io.open = function(path)
	if path == '/usr/share/pcat2_mini_display/managed-settings-v2' then
		return managedSettingsVersion and {
			read = function() return tostring(managedSettingsVersion) end,
			close = function() end
		} or nil
	end
	local files = {
		['/tmp/sysinfo/board_name'] = board,
		['/sys/class/backlight/backlight/brightness'] = '100',
		['/sys/class/backlight/backlight/max_brightness'] = '1666'
	}
	if path == '/sys/class/backlight/backlight/actual_brightness' then return nil end
	local value = assert(files[path], path)
	return { read = function() return value end, close = function() end }
end
io.read = function() return 'request' end
io.popen = function(command)
	assert(command:find('127.0.0.1:8081', 1, true))
	local method = command:match('/api/v1/([%w_]+)')
	local result = assert(({ go_get_status = 'display-status', go_get_max_backlight = 'brightness', go_changePage = 'page', go_frame = previewFrame })[method])
	return { read = function() return displayUp and result or nil end, close = function() end }
end
os.execute = function(command)
	local name, action = command:match('^/etc/init.d/([%w-]+) (%w+) ')
	assert(config[name] and action, command)
	if action == 'start' or action == 'stop' then running[name] = action == 'start' end
	if action == 'restart' then restarts = restarts + 1 end
	return 0
end

local output = print
print = function() end
local function invoke(method, data)
	arg, payload, reply = { 'call', method }, data or {}, nil
	dofile(script)
	assert(reply and type(reply.ok) == 'boolean', method)
	return reply
end

config[manager].enabled, config[display].enabled = nil, nil
local defaults = invoke('status')
assert(defaults.manager.enabled and defaults.display.enabled)
config[manager].enabled, config[display].enabled = '0', '1'
local before = invoke('status')
assert(before.manager.running == false and not before.manager.enabled and before.display.enabled)
assert(invoke('service', { name = 'manager', action = 'enable' }).ok)
local status = invoke('status')
assert(status.manager.running and status.manager.enabled)
assert(status.power.battery == 100 and status.power.batteryMv == 8390 and status.power.limit == 80)
assert(status.display.backlight == 100 and status.display.backlightMax == 1666 and status.display.effectiveBrightness == 100)
assert(status.display.cellularSignal == nil)
cellularSignal = { source = 'nr', rsrp = -98, held = true }
local signal = invoke('status').display.cellularSignal
assert(signal.source == 'nr' and signal.rsrp == -98 and signal.held)
cellularSignal = { source = 'lte_anchor', rsrp = -85 }
signal = invoke('status').display.cellularSignal
assert(signal.source == 'lte_anchor' and signal.rsrp == -85 and signal.held == false)
cellularSignal.rsrp = 255
assert(invoke('status').display.cellularSignal == nil)
cellularSignal = nil
power['charge-percentage'] = 0
assert(invoke('status').power.battery == 0)
assert(invoke('charge_limit', { limit = 85 }).ok and limit == 85)
assert(invoke('charge_limit', { limit = 101 }).error == 'invalid_limit')
pmuUp = false
assert(invoke('charge_limit', { limit = 80 }).error == 'pmu_unavailable')
assert(invoke('status').ok)

assert(invoke('display_settings', { brightness = '50', sms = '0', batterySeconds = '30', dcSeconds = '180' }).ok)
status = invoke('status')
assert(status.display.brightness == '50' and status.display.sms == '0' and restarts == 1)
assert(status.display.batterySeconds == '30' and status.display.dcSeconds == '180')
assert(status.display.dimmer.power == 'dc' and status.display.dimmer.activeSeconds == 180)
assert(status.display.dimmer.batterySeconds == 30 and status.display.dimmer.dcSeconds == 180)
hasDimmerStatus = false
assert(invoke('status').display.effectiveBrightness == 100)
assert(invoke('status').display.dimmer == nil)
hasDimmerStatus = true
assert(invoke('display_settings', { brightness = '101', sms = '0' }).error == 'invalid_brightness')
assert(invoke('display_settings', { brightness = '25', sms = 'yes' }).error == 'invalid_sms')
assert(invoke('display_settings', { brightness = '25', sms = '0', batterySeconds = '0' }).error == 'invalid_dimmer_time')
assert(config[display].max_brightness == '50' and restarts == 1)
assert(invoke('service', { name = 'display', action = 'stop' }).ok)
assert(invoke('status').display.enabled and invoke('status').display.running == false)
assert(invoke('display_settings', { brightness = '', sms = '', batterySeconds = '', dcSeconds = '' }).ok)
assert(not config[display].max_brightness and not config[display].dimmer_time_on_dc and restarts == 1)
assert(invoke('service', { name = 'display', action = 'enable' }).ok)
assert(invoke('service', { name = 'display', action = 'restart' }).ok and restarts == 2)
assert(invoke('next_page').ok)
displayUp = false
assert(invoke('next_page').error == 'display_unavailable')
assert(invoke('status').display.effectiveBrightness == nil)
serviceStatus = false
assert(invoke('status').display.running == nil)
assert(invoke('display_settings', { brightness = '25', sms = '1' }).error == 'apply_unknown')
assert(config[display].max_brightness == '25')
assert(invoke('service', { name = 'manager', action = 'disable' }).ok)
assert(invoke('service', { name = 'manager', action = 'restart' }).error == 'service_disabled')
assert(invoke('service', { name = 'rpcd', action = 'restart' }).error == 'invalid_service')
assert(invoke('service', { name = 'display', action = 'reload' }).error == 'invalid_action')

serviceStatus = true
local settings = { brightness = '70', sms = '1', minBrightness = '0', smsLimit = '12',
	pingSite0 = 'example.test:8443', pingType0 = 'tcp',
	pingSite1 = 'https://example.test/generate_204', pingType1 = 'https', theme = 'aurora' }
assert(invoke('display_settings', settings).ok)
status = invoke('status')
assert(status.display.managedSettings and status.display.minBrightness == '0')
assert(status.display.smsLimit == '12' and status.display.theme == 'aurora')
assert(status.display.pingSite0 == settings.pingSite0 and status.display.pingType0 == 'tcp')
assert(status.display.pingSite1 == settings.pingSite1 and status.display.pingType1 == 'https')
assert(invoke('display_settings', { brightness = '10', sms = '', minBrightness = '80' }).error == 'invalid_min_brightness')
assert(invoke('display_settings', { brightness = '70', sms = '', smsLimit = '101' }).error == 'invalid_sms_limit')
assert(invoke('display_settings', { brightness = '70', sms = '', pingType0 = 'ssh' }).error == 'invalid_ping')
assert(invoke('display_settings', { brightness = '70', sms = '', pingSite0 = 'bad host' }).error == 'invalid_ping')
assert(invoke('display_settings', { brightness = '70', sms = '', theme = 'other' }).error == 'invalid_theme')
assert(invoke('display_settings', { brightness = '70', sms = '1', minBrightness = '', theme = '' }).ok)
assert(not config[display].min_brightness and not config[display].color_theme)
assert(config[display].sms_limit == '12')
assert(status.display.movementWakeSupported and status.display.movementWake)
assert(invoke('display_settings', { brightness = '70', sms = '1', movementWake = false }).ok)
assert(config[display].movement_wake == '0' and not invoke('status').display.movementWake)
assert(invoke('display_settings', { brightness = '70', sms = '1' }).ok)
assert(config[display].movement_wake == '0')
assert(invoke('display_settings', { brightness = '70', sms = '1', movementWake = 'off' }).error == 'invalid_movement_wake')
assert(invoke('display_settings', { brightness = '70', sms = '1', movementWake = true }).ok)
assert(config[display].movement_wake == '1' and invoke('status').display.movementWake)

managedSettingsVersion = 2
status = invoke('status')
assert(status.display.managedSettings and not status.display.movementWakeSupported)
assert(invoke('display_settings', { brightness = '70', sms = '1', movementWake = false }).error == 'display_update_required')
assert(config[display].movement_wake == '1')
assert(invoke('display_settings', { brightness = '70', sms = '1', minBrightness = '10' }).ok)

managedSettingsVersion = nil
assert(invoke('status').display.managedSettings == false)
assert(invoke('display_settings', { brightness = '70', sms = '1', theme = 'aurora' }).error == 'display_update_required')
assert(invoke('display_settings', { brightness = '60', sms = '1' }).ok)
displayUp = true
assert(invoke('display_preview').png == 'encoded')
previewFrame = 'not a PNG'
assert(invoke('display_preview').error == 'display_unavailable')
previewFrame = '\137PNG\r\n\26\n'
assert(invoke('display_preview').error == 'display_unavailable')

lockMode = 'busy'
assert(invoke('next_page').error == 'busy')
lockMode = 'broken'
assert(invoke('next_page').error == 'lock_failed' and #logs == 1)
board = 'widora,mangopi-m28c'
assert(invoke('status').error == 'unsupported_board')
assert(invoke('display_preview').error == 'unsupported_board')
output('Photonicat 2 RPC regression tests passed')
