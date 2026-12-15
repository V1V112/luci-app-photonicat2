local script = "luci-app-photonicat2/root/usr/libexec/rpcd/photonicat2"
local board, payload, reply, packet = 'ariaboard,photonicat2'
local manager, display = 'pcat-manager', 'pcat2-display-mini'
local config = { [manager] = { enabled = '0' }, [display] = { enabled = '1' } }
local running = { [manager] = false, [display] = true }
local lockMode, serviceStatus, pmuUp, displayUp = 'ok', true, true, true
local restarts, logs = 0, {}
local managedSettingsVersion, hasDimmerStatus = 4, true
local cellularSignal
local previewFrame = '\137PNG\r\n\26\nIEND\174B\096\130'
local power = { ['battery-voltage'] = 8390, ['charge-percentage'] = 10000 }
local limit = 80
local fanMode, fanLevel, fanCode, fanWrites = 'system', 0, 0, 0
local fw, direct, ioMask = 'RA2E1260726005', false, 3
local directRead, directDisableAck, directReadAfterDisable
local lastOperation, lastAck, rejected, noAck, ignored
local policyAck, car, carDelay, schedule, writes = 1, false, 0, {}, 0
local channels = { 1, 0, 0, 0, 0, 2, 8, 30, 20, 0, 1, 0, 1 }
local submitted

package.preload['luci.jsonc'] = function()
	return {
		stringify = function(data)
			if data.command then packet = data; return data.command end
			reply = data
			return '{}'
		end,
		parse = function(raw)
			if raw == 'request' then return payload end
			if raw == 'submitted-events' then return submitted end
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
			elseif packet.command == 'luci-fan-get' then
				result.mode, result.manualLevel, result.level = fanMode, fanLevel, fanLevel
				result.maximum, result.available, result.rpm, result.temperature = 9, true, 2200, 46000
			elseif packet.command == 'luci-fan-set' then
				fanWrites = fanWrites + 1
				result.code = fanCode
				if fanCode == 0 then fanMode, fanLevel = packet.mode, packet.level end
			elseif packet.command == 'charge-threshold-get' then
				result.value = limit
			elseif packet.command == 'charge-threshold-set' then
				limit = packet.value
			elseif packet.command == 'pmu-fw-version-get' then
				result.version = fw
			elseif packet.command == 'charger-on-auto-start-get' then
				result.state, result.timeout = car and 1 or 0, carDelay
				result['mcu-ack'], result['mcu-supported'] = policyAck, true
			elseif packet.command == 'schedule-power-event-get' then
				result['event-list'] = schedule
				result['mcu-ack'], result['mcu-supported'] = policyAck, true
			elseif packet.command == 'luci-power-policy-set' then
				writes = writes + 1
				car, carDelay, schedule = packet['charger-state'], packet['charger-timeout'], packet['event-list'] or {}
			elseif packet.command == 'luci-mcu-request' then
				lastOperation = packet.operation
				result.ticket = 17
				if lastOperation == 'direct-get' then lastAck = { directRead or (direct and 0x81 or 0x82) }
				elseif lastOperation == 'direct-disable' then
					direct, lastAck = false, { directDisableAck or 0x55 }
					if directReadAfterDisable then directRead = directReadAfterDisable end
				elseif lastOperation == 'io-get' then lastAck = { ioMask }
				elseif lastOperation == 'io-set' then
					writes = writes + 1
					if not ignored then ioMask = packet.mask end
					lastAck = { rejected and 0xEE or 0x55 }
				elseif lastOperation == 'io-schedule-get' then lastAck = channels
				elseif lastOperation == 'io-schedule-set' then
					assert(packet.beeper.mode == 'timed' and packet.beeper.start_hour == 8 and
						packet.beeper.start_minute == 30 and packet.beeper.end_hour == 20)
					channels[1] = packet.led.mode == 'on' and 1 or 0
					channels[11] = channels[1]
					lastAck = { 0x55 }
				else error(lastOperation) end
			elseif packet.command == 'luci-mcu-result' then
				assert(packet.ticket == 17)
				result.state, result.bytes = lastOperation == noAck and 2 or 1, lastAck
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
		nanosleep = function() end,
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

assert(invoke('status').display.idleRefreshSupported and invoke('status').display.idleRefresh == '')
assert(invoke('display_settings', { brightness = '70', sms = '1', idleRefresh = '30' }).ok)
assert(config[display].idle_refresh_seconds == '30' and invoke('status').display.idleRefresh == '30')
assert(invoke('display_settings', { brightness = '70', sms = '1', idleRefresh = '0' }).error == 'invalid_idle_refresh')
assert(invoke('display_settings', { brightness = '70', sms = '1', idleRefresh = '3601' }).error == 'invalid_idle_refresh')
assert(invoke('display_settings', { brightness = '70', sms = '1', idleRefresh = '1.5' }).error == 'invalid_idle_refresh')
assert(config[display].idle_refresh_seconds == '30')
assert(invoke('display_settings', { brightness = '70', sms = '1', idleRefresh = '' }).ok)
assert(not config[display].idle_refresh_seconds)

managedSettingsVersion = 3
status = invoke('status')
assert(status.display.managedSettings and not status.display.idleRefreshSupported and status.display.movementWakeSupported)
assert(invoke('display_settings', { brightness = '70', sms = '1', idleRefresh = '15' }).error == 'display_update_required')
assert(not config[display].idle_refresh_seconds)
assert(invoke('display_settings', { brightness = '70', sms = '1', minBrightness = '10' }).ok)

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
assert(invoke('power_status').error == 'unsupported_board')
board, lockMode, pmuUp = 'ariaboard,photonicat2', 'ok', true
local snapshot = invoke('power_status')
assert(snapshot.ok and snapshot.version == fw and snapshot.policy.mode == 'normal')
assert(snapshot.device.led and snapshot.device.beeper)
assert(invoke('device_controls', { led = 'off', beeper = 'keep' }).ok and ioMask == 2)
assert(invoke('device_controls', { led = 'keep', beeper = 'off' }).ok and ioMask == 0)
ignored = true
assert(invoke('device_controls', { led = 'on', beeper = 'keep' }).error == 'mcu_mismatch')
ignored, rejected = false, true
assert(invoke('device_controls', { led = 'off', beeper = 'keep' }).error == 'mcu_rejected')
rejected, noAck = false, 'io-get'
local priorWrites = writes
snapshot = invoke('power_status')
assert(snapshot.device == nil and snapshot.deviceError == 'mcu_no_reply')
assert(invoke('device_controls', { led = 'on', beeper = 'keep' }).error == 'mcu_no_reply')
assert(writes == priorWrites)
noAck, fw = nil, 'RA2E1260808000'
snapshot = invoke('power_status')
assert(snapshot.device.led and not snapshot.device.beeper)
assert(snapshot.device.channels.beeper.mode == 'timed')
assert(invoke('device_controls', { led = 'off', beeper = 'keep' }).ok)

direct = true
assert(invoke('power_status').policy.mode == 'direct')
assert(invoke('power_policy', { mode = 'car', delay = 30 }).ok and not direct)
snapshot = invoke('power_status')
assert(snapshot.policy.mode == 'car' and snapshot.policy.carDelay == 30)
assert(invoke('power_policy', { mode = 'normal' }).ok)
assert(invoke('power_status').policy.mode == 'normal')

-- RA2E1261109001 answers the direct-mode query with 0xFF.
fw, directRead, directDisableAck = 'RA2E1261109001', 0xFF, 0xFF
snapshot = invoke('power_status')
assert(snapshot.policy.confirmed and snapshot.policy.configuredMode == 'normal')
assert(snapshot.policy.mode == nil and snapshot.policy.directUnreported and snapshot.policyError == 'direct_state_unreported')
local writesBeforePolicy = writes
assert(invoke('power_policy', { mode = 'car', delay = 30 }).error == 'direct_disable_unconfirmed')
assert(writes == writesBeforePolicy)
directDisableAck = 0x00
assert(invoke('power_policy', { mode = 'car', delay = 30 }).ok and writes == writesBeforePolicy + 1)
snapshot = invoke('power_status')
assert(snapshot.policy.configuredMode == 'car' and snapshot.policy.directUnreported and snapshot.policy.mode == nil)

directReadAfterDisable = 0x81
assert(invoke('power_policy', { mode = 'normal' }).error == 'direct_disable_unconfirmed')
assert(writes == writesBeforePolicy + 1)
fw, directRead, directReadAfterDisable = 'RA2E1260808000', 0xFF, nil
assert(invoke('power_policy', { mode = 'normal' }).error == 'direct_disable_unconfirmed')
assert(writes == writesBeforePolicy + 1)

directDisableAck = 0x82
assert(invoke('power_policy', { mode = 'car', delay = 30 }).ok and writes == writesBeforePolicy + 2)
directRead, directDisableAck = nil, nil
assert(invoke('power_policy', { mode = 'normal' }).ok)
policyAck = 2
snapshot = invoke('power_status')
assert(snapshot.policy.mode == nil and snapshot.policyError == 'policy_unconfirmed')

submitted = { { time = '08:00', action = 'startup', days = 3 },
	{ time = '08:00', action = 'shutdown', days = 4 } }
package.preload['nixio.fs'] = function()
	return {
		dir = function() return coroutine.wrap(function() coroutine.yield('rtc1') end) end,
		readlink = function(path)
			assert(path == '/sys/class/rtc/rtc1/device/driver')
			return '/sys/bus/serial/drivers/photonicat-pm'
		end
	}
end
local originalOpen = io.open
io.open = function(path)
	if path == '/sys/class/rtc/rtc1/since_epoch' then
		return { read = function() return tostring(os.time()) end, close = function() end }
	end
	return originalOpen(path)
end
policyAck = 1
assert(invoke('power_policy', { mode = 'timer', events = 'submitted-events' }).ok)
snapshot = invoke('power_status')
assert(snapshot.policy.mode == 'timer' and #snapshot.policy.events == 2 and not snapshot.policy.otherEvents)
assert(schedule[1]['enable-bits'] == 56 and schedule[1]['dow-bits'] == 3 and schedule[1].action == 1)
submitted[2].days = 2
assert(invoke('power_policy', { mode = 'timer', events = 'submitted-events' }).error == 'conflicting_events')

assert(invoke('fan_settings', { mode = 'system', level = 3 }).error == 'invalid_fan_settings')
assert(invoke('fan_settings', { mode = 'manual', level = 10 }).error == 'invalid_fan_settings')
assert(invoke('fan_settings', { mode = 'manual', level = 2.5 }).error == 'invalid_fan_settings')
assert(fanWrites == 0)
assert(invoke('fan_settings', { mode = 'manual', level = 4 }).ok and fanWrites == 1)
running[manager] = true
local fan = invoke('status').fan
assert(fan.mode == 'manual' and fan.level == 4 and fan.rpm == 2200 and fan.temperature == 46000)
fanCode = 3
assert(invoke('fan_settings', { mode = 'auto', level = 4 }).error == 'fan_kernel_managed')
fanCode = 5
assert(invoke('fan_settings', { mode = 'auto', level = 4 }).error == 'fan_apply_unconfirmed')

output('Photonicat 2 RPC regression tests passed')
