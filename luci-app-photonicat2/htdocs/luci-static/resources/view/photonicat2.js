'use strict';
'require view';
'require rpc';
'require poll';
'require ui';
'require view.photonicat2-power as powerControls';

var status = rpc.declare({ object: 'photonicat2', method: 'status', reject: true });
var service = rpc.declare({ object: 'photonicat2', method: 'service', params: ['name', 'action'], reject: true });
var chargeLimit = rpc.declare({ object: 'photonicat2', method: 'charge_limit', params: ['limit'], reject: true });
var fanSettings = rpc.declare({ object: 'photonicat2', method: 'fan_settings', params: ['mode', 'level', 'pwm'], reject: true });
var displaySettings = rpc.declare({ object: 'photonicat2', method: 'display_settings', params: ['brightness', 'sms', 'batterySeconds', 'dcSeconds',
	'minBrightness', 'smsLimit', 'pingSite0', 'pingType0', 'pingSite1', 'pingType1', 'theme', 'movementWake'], reject: true });
var nextPage = rpc.declare({ object: 'photonicat2', method: 'next_page', reject: true });
var preview = rpc.declare({ object: 'photonicat2', method: 'display_preview', reject: true });
var maxDimmerSeconds = 2147483647;

var errors = {
	invalid_limit: _('充电上限应为 50–100 的整数。'),
	invalid_min_brightness: _('最低亮度应为 0–100 的整数，且不能超过亮度上限。'),
	invalid_sms_limit: _('短信条数应为 1–100 的整数。'),
	invalid_ping: _('探测目标不能包含空格，长度应在 255 字符以内。'),
	invalid_theme: _('无效的副屏配色。'),
	display_update_required: _('新增设置需要配套升级副屏服务。'),
	invalid_brightness: _('亮度上限应为 0–100 的整数。'),
	invalid_movement_wake: _('无效的移动唤醒设置。'),
	invalid_dimmer_time: _('亮屏时间应为 1–2147483647 秒的整数。'),
	invalid_sms: _('无效的短信页设置。'),
	invalid_request: _('设备管理请求格式错误。'),
	invalid_service: _('无效的服务。'),
	invalid_action: _('无效的操作。'),
	unsupported_board: _('此设备不支持光影猫二代管理。'),
	pmu_unavailable: _('电源管理服务无响应。'),
	display_unavailable: _('副屏接口无响应。'),
	service_disabled: _('请先启用服务。'),
	service_failed: _('服务操作失败，请查看系统日志。'),
	config_failed: _('配置保存失败。'),
	apply_unknown: _('设置已保存，暂时无法确认副屏服务状态。'),
	restart_failed: _('配置已保存，副屏重启失败，请查看系统日志。'),
	lock_failed: _('无法打开或锁定管理接口的写入锁，请查看系统日志。'),
	backend_unavailable: _('设备管理接口发生内部错误，请查看系统日志中的 luci-photonicat2。'),
	busy: _('有另一项管理操作正在执行，请稍后重试。'),
	invalid_fan_settings: _('请选择有效的风扇模式，并填写有效的档位或 PWM 百分比。'),
	fan_unavailable: _('未找到光影猫二代风扇的档位接口。'),
	fan_kernel_managed: _('风扇当前由内核温控管理。'),
	fan_service_unavailable: _('风扇控制需要运行配套版本的电源管理服务。'),
	fan_apply_unconfirmed: _('风扇设置已保存，驱动状态暂未确认。服务将继续尝试应用。'),
	fan_pwm_unavailable: _('当前驱动支持档位调速。1% 步进的 PWM 调速需要配套驱动。')
};

var fanModes = { system: _('系统温控'), auto: _('自动调速'), manual: _('手动档位') };

function check(reply) {
	if (!reply || reply.ok !== true)
		throw new Error((reply && errors[reply.error]) || _('无法访问设备管理接口。'));
	return reply;
}

function row(label, control, id) {
	return E('div', { 'class': 'cbi-value' }, [
		E(id ? 'label' : 'span', { 'class': 'cbi-value-title', 'for': id }, label),
		E('div', { 'class': 'cbi-value-field' }, control)
	]);
}

function entry(id, min, max) {
	return E('input', { id: id, type: 'number', min: min, max: max, step: 1, style: 'width: 8em' });
}

function select(id, options) {
	return E('select', { id: id }, options.map(function(option) {
		return E('option', { value: option[0] }, option[1]);
	}));
}

function invalidNumber(input, min, max) {
	return input.validity.badInput || (input.value !== '' &&
		(!/^\d+$/.test(input.value) || Number(input.value) < min || Number(input.value) > max));
}

return view.extend({
	handleSave: null,
	handleSaveApply: null,
	handleReset: null,

	render: function() {
		var editable = L.hasViewPermission() === true;
		var powerPanel = powerControls.create(editable);
		var state, busy = false, refreshInFlight = null;
		var edited = { power: false, fan: false, display: false };
		var buttons = [];
		var notice = E('p', { 'role': 'status', 'aria-live': 'polite' }, _('正在读取状态…'));
		var powerState = E('span');
		var displayState = E('span');
		var battery = E('span');
		var supply = E('span');
		var currentLimit = E('span');
		var effectiveBrightness = E('span');
		var actualBrightness = E('span');
		var activeDimmer = E('span', {}, '—');
		var cellularSignal = E('span', {}, '—');
		var signalSources = { nr: 'NR', lte: 'LTE', lte_anchor: _('LTE 锚点') };
		var limit = entry('pcat2-charge-limit', 50, 100);
		var fanCurrentMode = E('span'), fanRPM = E('span'), fanLevel = E('span');
		var fanPWM = E('span');
		var fanCurrentLevelRow = row(_('当前档位'), fanLevel);
		var fanCurrentPWMRow = row(_('当前 PWM 占空比'), fanPWM);
		var fanTemperature = E('span');
		var fanState = E('p', { role: 'status', 'aria-live': 'polite' });
		var fanMode = select('pcat2-fan-mode', [['auto', fanModes.auto], ['manual', fanModes.manual]]);
		var fanManualLevel = entry('pcat2-fan-level', 0, 9);
		var fanLevelRow = row(_('手动档位'), fanManualLevel, fanManualLevel.id);
		var fanManualPWM = entry('pcat2-fan-pwm', 0, 100);
		var fanPWMRow = row(_('手动 PWM 占空比（%）'), fanManualPWM, fanManualPWM.id);
		var brightness = entry('pcat2-max-brightness', 0, 100);
		var batterySeconds = entry('pcat2-battery-seconds', 1, maxDimmerSeconds);
		var dcSeconds = entry('pcat2-dc-seconds', 1, maxDimmerSeconds);
		var displayInputs = [brightness, batterySeconds, dcSeconds];
		var sms = E('select', { id: 'pcat2-sms' }, [
			E('option', { value: '' }, _('使用副屏原配置')),
			E('option', { value: '1' }, _('显示')),
			E('option', { value: '0' }, _('隐藏'))
		]);
		var movementWake = E('input', { id: 'pcat2-movement-wake', type: 'checkbox', role: 'switch' });
		var movementWakeRow = row(_('移动唤醒'), movementWake, movementWake.id);
		movementWakeRow.hidden = true;
		var minBrightness = entry('pcat2-min-brightness', 0, 100);
		var smsLimit = entry('pcat2-sms-limit', 1, 100);
		var inherited = _('使用副屏原配置');
		var modes = [['', inherited], ['icmp', 'ICMP'], ['tcp', 'TCP'], ['http', 'HTTP'], ['https', 'HTTPS']];
		var pingSite0 = E('input', { id: 'pcat2-ping-site0', type: 'text', maxlength: 255 });
		var pingSite1 = E('input', { id: 'pcat2-ping-site1', type: 'text', maxlength: 255 });
		var pingType0 = select('pcat2-ping-type0', modes);
		var pingType1 = select('pcat2-ping-type1', modes);
		var theme = select('pcat2-theme', [
			['', inherited], ['mono_classic', _('经典黄')], ['neon_cyber', _('霓虹')],
			['aurora', _('极光')], ['sunset_synth', _('落日')]
		]);
		var advanced = { minBrightness: minBrightness, smsLimit: smsLimit, pingSite0: pingSite0,
			pingType0: pingType0, pingSite1: pingSite1, pingType1: pingType1, theme: theme };
		var updateRequired = E('p', { 'class': 'cbi-value-description', hidden: true }, errors.display_update_required);
		var previewImage = E('img', { alt: _('副屏当前画面'), width: 172, height: 320, hidden: true,
			style: 'display: none; vertical-align: top; max-width: 100%' });
		var previewNotice = E('span', { role: 'status', 'aria-live': 'polite' });
		var previewPending = false;
		var previewButton = E('button', { type: 'button', 'class': 'btn cbi-button', disabled: true, click: function() {
			if (!state || !state.display.running || busy || previewPending) return;
			previewPending = true;
			previewNotice.textContent = _('正在读取画面…');
			setControls();
			return preview().then(check).then(function(report) {
				if (typeof report.png !== 'string') throw new Error(errors.display_unavailable);
				previewImage.src = 'data:image/png;base64,' + report.png;
				previewImage.hidden = false;
				previewImage.style.display = 'inline-block';
				previewNotice.textContent = '';
			}).catch(function(err) {
				previewNotice.textContent = err.message;
			}).finally(function() {
				previewPending = false;
				setControls();
			});
		} }, _('刷新预览'));
		limit.addEventListener('input', function() { edited.power = true; });
		fanMode.addEventListener('change', function() {
			edited.fan = true;
			setControls();
		});
		fanManualLevel.addEventListener('input', function() { edited.fan = true; });
		fanManualPWM.addEventListener('input', function() { edited.fan = true; });
		displayInputs.forEach(function(input) {
			input.placeholder = _('留空使用副屏原配置');
			input.addEventListener('input', function() { edited.display = true; });
		});
		Object.values(advanced).forEach(function(input) {
			input.placeholder = inherited;
			input.addEventListener('input', function() { edited.display = true; });
			input.addEventListener('change', function() { edited.display = true; });
		});
		sms.addEventListener('change', function() { edited.display = true; });
		movementWake.addEventListener('change', function() { edited.display = true; });

		function canSetFan(report) {
			return report.manager.running && report.fan && report.fan.available && !report.fan.kernelManaged;
		}

		function setControls() {
			buttons.forEach(function(item) {
				item.node.disabled = busy || !editable || !state || !item.allowed(state);
			});
			limit.disabled = busy || !editable || !state || !state.manager.running;
			fanMode.disabled = fanManualLevel.disabled = fanManualPWM.disabled =
				busy || !editable || !state || !canSetFan(state);
			var pwmSupported = state && state.fan && state.fan.pwmSupported === true;
			fanLevelRow.hidden = fanMode.value !== 'manual' || pwmSupported;
			fanPWMRow.hidden = fanMode.value !== 'manual' || !pwmSupported;
			fanCurrentLevelRow.hidden = pwmSupported;
			fanCurrentPWMRow.hidden = !pwmSupported;
			displayInputs.concat(sms).forEach(function(input) { input.disabled = busy || !editable || !state; });
			Object.values(advanced).forEach(function(input) {
				input.disabled = busy || !editable || !state || !state.display.managedSettings;
			});
			movementWakeRow.hidden = !state || !state.display.movementWakeSupported;
			movementWake.disabled = movementWakeRow.hidden || busy || !editable;
			updateRequired.hidden = !state || state.display.managedSettings === true;
			previewButton.disabled = busy || previewPending || !state || !state.display.running;
			if (state && state.display.running === false) {
				previewImage.removeAttribute('src');
				previewImage.style.display = 'none';
				previewImage.hidden = true;
			}
		}

		function description(item) {
			var running = item.running === true ? _('运行中') : item.running === false ? _('已停止') : _('状态未知');
			return running + ' · ' + (item.enabled ? _('开机启用') : _('开机停用'));
		}

		function value(raw, unit, scale) {
			return typeof raw === 'number' ? (scale ? (raw / scale).toFixed(2) : String(raw)) + unit : '—';
		}

		function updateFan(fan, boardTemperature) {
			fan = fan || {};
			fanCurrentMode.textContent = fan.kernelManaged ? fanModes.system : (fanModes[fan.mode] || '—');
			fanRPM.textContent = value(fan.rpm, ' RPM');
			fanTemperature.textContent = typeof fan.temperature === 'number' ?
				value(fan.temperature, ' °C', 1000) : value(boardTemperature, ' °C');
			fanLevel.textContent = typeof fan.level === 'number' ? fan.level + ' / ' + fan.maximum : '—';
			fanPWM.textContent = value(fan.pwm, '%');

			if (!fan.mode) fanState.textContent = errors.fan_service_unavailable;
			else if (!fan.available) fanState.textContent = errors.fan_unavailable;
			else if (fan.kernelManaged) fanState.textContent = errors.fan_kernel_managed;
			else if (fan.applyFailed) fanState.textContent = errors.fan_apply_unconfirmed;
			else if (fan.protection) fanState.textContent = _('温控保护生效，驱动档位已提高到最高档。');
			else if (!fan.pwmSupported) fanState.textContent = errors.fan_pwm_unavailable;
			else fanState.textContent = '';

			if (typeof fan.maximum === 'number') fanManualLevel.max = fan.maximum;
			if (!edited.fan) {
				fanMode.value = fan.mode === 'manual' ? 'manual' : 'auto';
				fanManualLevel.value = fan.mode === 'system' || fan.manualLevel == null ?
					Math.min(5, Number(fanManualLevel.max)) : fan.manualLevel;
				fanManualPWM.value = typeof fan.manualPWM === 'number' ? fan.manualPWM : 60;
			}
		}

		function updateBacklight(display) {
			var maximum = display.backlightMax;
			var current = display.backlight;
			var cap = display.effectiveBrightness;
			actualBrightness.textContent = value(current, '');
			effectiveBrightness.textContent = value(cap, '%');
			if (maximum > 0 && typeof current === 'number')
				actualBrightness.textContent = Math.round(current * 100 / maximum) + '% · ' + current + ' / ' + maximum;
			if (maximum > 0 && typeof cap === 'number')
				effectiveBrightness.textContent += ' · ' + Math.round(cap * maximum / 100) + ' / ' + maximum;
		}

		function refresh() {
			if (refreshInFlight) return refreshInFlight;
			refreshInFlight = status().then(check).then(function(report) {
				if (state && state.manager.running !== report.manager.running)
					powerPanel.refresh();
				state = report;
				var power = report.power || {};
				powerState.textContent = description(report.manager);
				displayState.textContent = description(report.display);
				battery.textContent = value(power.battery, '%') + ' / ' + value(power.batteryMv, ' V', 1000);
				supply.textContent = typeof power.onBattery === 'boolean' ?
					(power.onBattery ? _('电池供电') : _('外部供电') + ' · ' + value(power.chargerMv, ' V', 1000)) : '—';
				currentLimit.textContent = value(power.limit, '%');
				updateFan(report.fan, power.temperature);
				updateBacklight(report.display);
				var signal = report.display.cellularSignal;
				cellularSignal.textContent = signal && signalSources[signal.source] ?
					signalSources[signal.source] + ' · ' + value(signal.rsrp, ' dBm') +
					(signal.held ? ' · ' + _('短暂保留') : '') : '—';
				var dimmer = report.display.dimmer || {};
				var dimmerPower = dimmer.power === 'dc' ? _('外接电源') :
					dimmer.power === 'battery' ? _('电池供电') : _('供电状态未知');
				activeDimmer.textContent = typeof dimmer.activeSeconds === 'number' ?
					dimmerPower + ' · ' + value(dimmer.activeSeconds, ' s') : '—';
				batterySeconds.placeholder = typeof dimmer.batterySeconds === 'number' ?
					String(dimmer.batterySeconds) : inherited;
				dcSeconds.placeholder = typeof dimmer.dcSeconds === 'number' ?
					String(dimmer.dcSeconds) : inherited;
				if (!edited.power) limit.value = power.limit == null ? '' : power.limit;
				if (!edited.display) {
					brightness.value = report.display.brightness || '';
					sms.value = report.display.sms || '';
					movementWake.checked = report.display.movementWake === true;
					batterySeconds.value = report.display.batterySeconds || '';
					dcSeconds.value = report.display.dcSeconds || '';
					Object.keys(advanced).forEach(function(name) {
						advanced[name].value = report.display[name] || '';
					});
				}
				if (!busy && notice.dataset.readError === '1') {
					delete notice.dataset.readError;
					notice.textContent = '';
				}
			}).catch(function(err) {
				if (state) state.manager.running = state.display.running = null;
				powerState.textContent = displayState.textContent = _('状态未知');
				updateFan(null);
				[battery, supply, currentLimit, effectiveBrightness, actualBrightness, activeDimmer, cellularSignal].forEach(function(node) { node.textContent = '—'; });
				if (!busy) {
					notice.dataset.readError = '1';
					notice.textContent = err.message;
				}
			}).finally(function() {
				refreshInFlight = null;
				setControls();
			});
			return refreshInFlight;
		}

		function button(title, allowed, task, success, clearEdit) {
			var node = E('button', { 'type': 'button', 'class': 'btn cbi-button cbi-button-action', disabled: true, click: function() {
				if (busy || !editable || !state || !allowed(state)) return;
				busy = true;
				delete notice.dataset.readError;
				notice.textContent = _('正在处理…');
				setControls();
				return Promise.resolve(refreshInFlight).then(function() { return task(); }).then(check).then(function() {
					if (clearEdit) edited[clearEdit] = false;
					notice.textContent = success;
				}).catch(function(err) {
					notice.textContent = err.message;
				}).finally(function() {
					return refresh().finally(function() { busy = false; setControls(); });
				});
			} }, title);
			buttons.push({ node: node, allowed: allowed });
			return node;
		}

		function serviceButtons(key) {
			function action(title, name, allowed) {
				return button(title, function(report) { return allowed(report[key]); },
					function() {
						return service(key, name).then(function(result) {
							if (result && result.ok === true && key === 'manager' && name === 'restart')
								powerPanel.refresh();
							return result;
						});
					}, _('服务操作已提交。'));
			}
			return [
				action(_('启用并启动'), 'enable', function(item) { return !item.enabled || !item.running; }), ' ',
				action(_('重启'), 'restart', function(item) { return item.enabled && item.running; }), ' ',
				action(_('停止本次'), 'stop', function(item) { return item.running; }), ' ',
				action(_('停用'), 'disable', function(item) { return item.enabled || item.running; })
			];
		}

		var chargeButton = button(_('设定上限'), function(report) { return report.manager.running; }, function() {
			var number = Number(limit.value);
			if (!Number.isInteger(number) || number < 50 || number > 100) throw new Error(errors.invalid_limit);
			return chargeLimit(number);
		}, _('已向电源管理器提交，当前上限以随后读数为准。'), 'power');
		var fanButton = button(_('应用风扇设置'), canSetFan, function() {
			var manual = fanMode.value === 'manual';
			if (manual && state.fan.pwmSupported === true) {
				var pwm = fanManualPWM.valueAsNumber;
				if (!Number.isInteger(pwm) || pwm < 0 || pwm > 100)
					throw new Error(errors.invalid_fan_settings);
				return fanSettings('manual', undefined, pwm);
			}
			var level = fanManualLevel.valueAsNumber;
			if (manual && (!Number.isInteger(level) || level < 0 || level > state.fan.maximum))
				throw new Error(errors.invalid_fan_settings);
			var savedLevel = state.fan.mode === 'system' ? Math.min(5, state.fan.maximum) : state.fan.manualLevel;
			return fanSettings(fanMode.value, manual ? level : savedLevel);
		}, _('风扇设置已保存，驱动已接受设置。'), 'fan');
		var displayButton = button(_('保存副屏设置'), function() { return true; }, function() {
			if (invalidNumber(brightness, 0, 100)) throw new Error(errors.invalid_brightness);
			if (invalidNumber(batterySeconds, 1, maxDimmerSeconds) || invalidNumber(dcSeconds, 1, maxDimmerSeconds))
				throw new Error(errors.invalid_dimmer_time);

			var values = [brightness.value, sms.value, batterySeconds.value, dcSeconds.value];
			if (state.display.managedSettings) {
				if (invalidNumber(minBrightness, 0, 100) ||
					(minBrightness.value !== '' && brightness.value !== '' && Number(minBrightness.value) > Number(brightness.value)))
					throw new Error(errors.invalid_min_brightness);
				if (invalidNumber(smsLimit, 1, 100)) throw new Error(errors.invalid_sms_limit);
				values.push(minBrightness.value, smsLimit.value,
					pingSite0.value.trim(), pingType0.value, pingSite1.value.trim(), pingType1.value, theme.value);
			}
			if (state.display.movementWakeSupported) values.push(movementWake.checked);
			return displaySettings.apply(null, values);
		}, _('副屏设置已保存。'), 'display');
		var pageButton = button(_('下一页'), function(report) { return report.display.running; }, nextPage, _('已发送翻页指令。'));

		var powerTab = E('div', {
			'data-tab': 'power',
			'data-tab-title': _('电源管理')
		}, [
			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, _('电源服务与充电')),
				row(_('服务状态'), powerState),
				row(_('服务操作'), serviceButtons('manager')),
				row(_('电量 / 电池电压'), battery),
				row(_('供电状态'), supply),
				row(_('当前充电上限'), currentLimit),
				row(_('充电上限（%）'), [limit, ' ', chargeButton], limit.id)
			]),
			powerPanel.policyNode
		]);
		var deviceTab = E('div', { 'data-tab': 'device', 'data-tab-title': _('设备控制') }, [
			powerPanel.deviceNode,
			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, _('风扇管理')),
				row(_('当前模式'), fanCurrentMode),
				row(_('主板温度'), fanTemperature),
				row(_('风扇转速'), fanRPM),
				fanCurrentLevelRow,
				fanCurrentPWMRow,
				fanState,
				row(_('调速模式'), fanMode, fanMode.id),
				fanLevelRow,
				fanPWMRow,
				E('p', { 'class': 'cbi-value-description' },
					_('应用后由电源管理服务调速。高温或温度读数缺失时使用最高档。')),
				fanButton
			])
		]);
		var displayTab = E('div', { 'data-tab': 'display', 'data-tab-title': _('机身副屏') }, [
			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, _('机身副屏')),
				row(_('服务状态'), displayState),
				row(_('服务操作'), serviceButtons('display')),
				row(_('当前背光'), actualBrightness),
				row(_('当前亮度上限'), effectiveBrightness),
				row(_('当前变暗计时'), activeDimmer),
				row(_('副屏蜂窝信号'), cellularSignal),
				row(_('亮度上限（%）'), brightness, brightness.id),
				row(_('最低亮度（%）'), minBrightness, minBrightness.id),
				row(_('电池供电亮屏时间（秒）'), batterySeconds, batterySeconds.id),
				row(_('外接电源亮屏时间（秒）'), dcSeconds, dcSeconds.id),
				movementWakeRow,
				row(_('短信页'), sms, sms.id),
				row(_('短信条数'), smsLimit, smsLimit.id),
				row(_('探测站点 1'), [pingSite0, ' ', pingType0], pingSite0.id),
				row(_('探测站点 2'), [pingSite1, ' ', pingType1], pingSite1.id),
				row(_('副屏配色'), theme, theme.id),
				row(_('操作'), [displayButton, ' ', pageButton]),
				updateRequired,
				row(_('副屏预览'), [previewButton, ' ', previewNotice, E('div', {}, previewImage)]),
				E('p', { 'class': 'cbi-value-description' }, _('计时从最后一次按键或唤醒开始，到时后背光逐渐降到最低亮度。保存设置会重启正在运行的副屏。'))
			])
		]);
		var page = E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, _('光影猫二代设备管理')),
			notice,
			E('div', {}, [powerTab, deviceTab, displayTab])
		]);
		ui.tabs.initTabGroup([powerTab, deviceTab, displayTab]);
		notice.dataset.readError = '1';
		setControls();
		refresh();
		poll.add(function() { if (!busy) return refresh(); }, 10);
		return page;
	}
});
