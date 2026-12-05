'use strict';
'require view';
'require rpc';
'require poll';

var status = rpc.declare({ object: 'photonicat2', method: 'status', reject: true });
var service = rpc.declare({ object: 'photonicat2', method: 'service', params: ['name', 'action'], reject: true });
var chargeLimit = rpc.declare({ object: 'photonicat2', method: 'charge_limit', params: ['limit'], reject: true });
var displaySettings = rpc.declare({ object: 'photonicat2', method: 'display_settings', params: ['brightness', 'sms', 'batterySeconds', 'dcSeconds'], reject: true });
var nextPage = rpc.declare({ object: 'photonicat2', method: 'next_page', reject: true });
var maxDimmerSeconds = 2147483647;

var errors = {
	invalid_limit: _('充电上限应为 50–100 的整数。'),
	invalid_brightness: _('亮度上限应为 0–100 的整数。'),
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
	busy: _('有另一项管理操作正在执行，请稍后重试。')
};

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

return view.extend({
	handleSave: null,
	handleSaveApply: null,
	handleReset: null,

	render: function() {
		var editable = L.hasViewPermission() === true;
		var state, busy = false, refreshInFlight = null;
		var edited = { power: false, display: false };
		var buttons = [];
		var notice = E('p', { 'role': 'status', 'aria-live': 'polite' }, _('正在读取状态…'));
		var powerState = E('span');
		var displayState = E('span');
		var battery = E('span');
		var supply = E('span');
		var temperature = E('span');
		var currentLimit = E('span');
		var effectiveBrightness = E('span');
		var actualBrightness = E('span');
		var limit = entry('pcat2-charge-limit', 50, 100);
		var brightness = entry('pcat2-max-brightness', 0, 100);
		var batterySeconds = entry('pcat2-battery-seconds', 1, maxDimmerSeconds);
		var dcSeconds = entry('pcat2-dc-seconds', 1, maxDimmerSeconds);
		var displayInputs = [brightness, batterySeconds, dcSeconds];
		var sms = E('select', { id: 'pcat2-sms' }, [
			E('option', { value: '' }, _('使用副屏原配置')),
			E('option', { value: '1' }, _('显示')),
			E('option', { value: '0' }, _('隐藏'))
		]);
		limit.addEventListener('input', function() { edited.power = true; });
		displayInputs.forEach(function(input) {
			input.placeholder = _('留空使用副屏原配置');
			input.addEventListener('input', function() { edited.display = true; });
		});
		sms.addEventListener('change', function() { edited.display = true; });

		function setControls() {
			buttons.forEach(function(item) {
				item.node.disabled = busy || !editable || !state || !item.allowed(state);
			});
			limit.disabled = busy || !editable || !state || !state.manager.running;
			displayInputs.concat(sms).forEach(function(input) { input.disabled = busy || !editable || !state; });
		}

		function description(item) {
			var running = item.running === true ? _('运行中') : item.running === false ? _('已停止') : _('状态未知');
			return running + ' · ' + (item.enabled ? _('开机启用') : _('开机停用'));
		}

		function value(raw, unit, scale) {
			return typeof raw === 'number' ? (scale ? (raw / scale).toFixed(2) : String(raw)) + unit : '—';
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
				state = report;
				var power = report.power || {};
				powerState.textContent = description(report.manager);
				displayState.textContent = description(report.display);
				battery.textContent = value(power.battery, '%') + ' / ' + value(power.batteryMv, ' V', 1000);
				supply.textContent = typeof power.onBattery === 'boolean' ?
					(power.onBattery ? _('电池供电') : _('外部供电') + ' · ' + value(power.chargerMv, ' V', 1000)) : '—';
				temperature.textContent = value(power.temperature, ' °C');
				currentLimit.textContent = value(power.limit, '%');
				updateBacklight(report.display);
				if (!edited.power) limit.value = power.limit == null ? '' : power.limit;
				if (!edited.display) {
					brightness.value = report.display.brightness || '';
					sms.value = report.display.sms || '';
					batterySeconds.value = report.display.batterySeconds || '';
					dcSeconds.value = report.display.dcSeconds || '';
				}
				if (!busy && notice.dataset.readError === '1') {
					delete notice.dataset.readError;
					notice.textContent = '';
				}
			}).catch(function(err) {
				if (state) state.manager.running = state.display.running = null;
				powerState.textContent = displayState.textContent = _('状态未知');
				[battery, supply, temperature, currentLimit, effectiveBrightness, actualBrightness].forEach(function(node) { node.textContent = '—'; });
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
					function() { return service(key, name); }, _('服务操作已提交。'));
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
		var displayButton = button(_('保存副屏设置'), function() { return true; }, function() {
			if (brightness.validity.badInput || (brightness.value !== '' &&
				(!/^\d{1,3}$/.test(brightness.value) || Number(brightness.value) > 100)))
				throw new Error(errors.invalid_brightness);
			[batterySeconds, dcSeconds].forEach(function(input) {
			if (input.validity.badInput || (input.value !== '' &&
				(!/^\d+$/.test(input.value) || Number(input.value) < 1 || Number(input.value) > maxDimmerSeconds)))
					throw new Error(errors.invalid_dimmer_time);
			});
			return displaySettings(brightness.value, sms.value, batterySeconds.value, dcSeconds.value);
		}, _('副屏设置已保存。'), 'display');
		var pageButton = button(_('下一页'), function(report) { return report.display.running; }, nextPage, _('已发送翻页指令。'));

		var page = E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, _('光影猫二代')),
			notice,
			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, _('电源管理')),
				row(_('服务状态'), powerState),
				row(_('服务操作'), serviceButtons('manager')),
				row(_('电量 / 电池电压'), battery),
				row(_('供电状态'), supply),
				row(_('板温'), temperature),
				row(_('当前充电上限'), currentLimit),
				row(_('充电上限（%）'), [limit, ' ', chargeButton], limit.id)
			]),
			E('div', { 'class': 'cbi-section' }, [
				E('h3', {}, _('机身副屏')),
				row(_('服务状态'), displayState),
				row(_('服务操作'), serviceButtons('display')),
				row(_('当前背光'), actualBrightness),
				row(_('当前亮度上限'), effectiveBrightness),
				row(_('亮度上限（%）'), brightness, brightness.id),
				row(_('电池供电亮屏时间（秒）'), batterySeconds, batterySeconds.id),
				row(_('外接电源亮屏时间（秒）'), dcSeconds, dcSeconds.id),
				row(_('短信页'), sms, sms.id),
				row(_('操作'), [displayButton, ' ', pageButton]),
				E('p', { 'class': 'cbi-value-description' }, _('达到亮屏时间后背光会逐渐变暗，最低亮度为 0 时会熄屏。保存设置会重启正在运行的副屏。'))
			])
		]);
		notice.dataset.readError = '1';
		setControls();
		refresh();
		poll.add(function() { if (!busy) return refresh(); }, 10);
		return page;
	}
});
