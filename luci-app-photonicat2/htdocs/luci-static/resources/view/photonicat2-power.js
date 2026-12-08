'use strict';
'require baseclass';
'require rpc';

var status = rpc.declare({ object: 'photonicat2', method: 'power_status', reject: true });
var applyPolicy = rpc.declare({ object: 'photonicat2', method: 'power_policy',
	params: ['mode', 'delay', 'events'], reject: true });
var applyDevices = rpc.declare({ object: 'photonicat2', method: 'device_controls',
	params: ['led', 'beeper'], reject: true });

var modeNames = { normal: _('普通模式'), car: _('车载模式'), timer: _('定时模式'),
	direct: _('直供模式（设备已有设置）') };
var errors = {
	pmu_unavailable: _('电源管理服务或 Socket 接口无法访问。请检查 pcat-manager 是否已启动并随套件升级。'),
	driver_unavailable: _('pcat-manager 无法访问 /dev/pcat-pm-ctl。请检查 Photonicat 2 PMU 驱动。'),
	mcu_version_unknown: _('未读到可识别的 MCU 固件版本，无法确定设备控制接口。'),
	mcu_no_reply: _('MCU 未确认该命令。当前固件可能不支持此接口，或 MCU 通讯异常。'),
	mcu_bad_reply: _('MCU 未返回可识别的状态，功能暂不可用。'),
	direct_state_unreported: _('MCU 未报告直供模式状态。应用策略时将先尝试关闭直供，得到确认后才会保存新策略。'),
	direct_disable_unconfirmed: _('MCU 未确认直供模式已关闭，本次未写入新的电源策略。'),
	mcu_pending: _('正在等待 MCU 确认，请稍后刷新。'),
	mcu_rejected: _('MCU 拒绝了设备设置。'),
	mcu_mismatch: _('MCU 回读状态与所选设置不同。'),
	policy_ack_unknown: _('MCU 返回了无法识别的电源策略应答。请核对 MCU 固件与系统日志。'),
	policy_unconfirmed: _('无法确认 MCU 的接电开机或定时开机策略。请检查 MCU 支持情况和系统日志。'),
	rtc_unready: _('光影猫 RTC 无法与路由器时间同步。请检查系统时间和 PMU 驱动。'),
	invalid_mode: _('请选择普通、车载或定时模式。'),
	invalid_delay: _('关机延时须为 0 至 2147483647 秒的整数。'),
	invalid_events: _('请提供有效的时刻和星期。定时开机、关机各最多 6 条。'),
	conflicting_events: _('同一天的同一时刻不能同时安排开机和关机。'),
	invalid_controls: _('请为至少一个设备选择启用或禁用。'),
	config_failed: _('pcat-manager 无法保存电源策略，请检查设备存储和系统日志。'),
	apply_unknown: _('无法确认策略是否完整应用。请核对刷新后的状态和系统日志。'),
	busy: _('有另一项管理操作正在执行，请稍后重试。'),
	lock_failed: _('无法锁定管理接口，请检查系统日志。'),
	unsupported_board: _('此页面需要光影猫二代。')
};
var weekdays = [_('周日'), _('周一'), _('周二'), _('周三'), _('周四'), _('周五'), _('周六')];
var scheduleActions = [['startup', _('开机')], ['shutdown', _('关机')]];
var deviceActions = [['keep', _('保持当前设置')], ['on', _('启用')], ['off', _('禁用')]];

function selection(id, options) {
	return E('select', { id: id, 'class': 'cbi-input-select' }, options.map(function(option) {
		return E('option', { value: option[0] }, option[1]);
	}));
}

function row(label, value, id) {
	return E('div', { 'class': 'cbi-value' }, [
		E(id ? 'label' : 'span', { 'class': 'cbi-value-title', 'for': id }, label),
		E('div', { 'class': 'cbi-value-field' }, value)
	]);
}

function message(code) {
	return errors[code] || _('无法访问电源管理接口。请查看系统日志。');
}

function enabledText(device, channel) {
	if (!device)
		return '—';
	var state = device[channel] ? _('已启用') : _('已禁用');
	var policy = device.channels && device.channels[channel];
	return policy && policy.mode === 'timed' ? state + ' · ' + _('按 MCU 时段切换') : state;
}

return baseclass.extend({
	create: function(editable) {
		var busy = false, current = {}, events = [];
		var policyLoaded = false, devicesLoaded = false;
		var policyNotice = E('p', { role: 'status', 'aria-live': 'polite' });
		var deviceNotice = E('p', { role: 'status', 'aria-live': 'polite' });
		var mcu = E('span'), currentMode = E('span');
		var currentLed = E('span'), currentBeeper = E('span');
		var policyError = E('p'), deviceError = E('p'), otherEvents = E('p');
		var mode = selection('pcat-mode', [['normal', modeNames.normal], ['car', modeNames.car], ['timer', modeNames.timer]]);
		var delay = E('input', { id: 'pcat-car-delay', type: 'number', min: '0', max: '2147483647', step: '1', value: '30' });
		var carOptions = E('div', {}, [
			row(_('断开外部电源后的关机延时（秒）'), delay, delay.id),
			E('p', {}, _('延时关机适用于设备因外部供电自动开机的情况。'))
		]);
		var scheduleList = E('div');
		var addEvent = E('button', { type: 'button', 'class': 'cbi-button' }, _('添加定时规则'));
		var timerOptions = E('div', {}, [
			E('p', {}, _('规则按路由器时区每周重复。开机和关机各最多 6 条。')),
			otherEvents, scheduleList, addEvent
		]);
		var led = selection('pcat-power-led', deviceActions);
		var beeper = selection('pcat-power-beeper', deviceActions);
		var refreshPolicy = E('button', { type: 'button', 'class': 'cbi-button' }, _('刷新电源状态'));
		var refreshDevices = E('button', { type: 'button', 'class': 'cbi-button' }, _('刷新指示灯和蜂鸣器状态'));
		var policyButton = E('button', { type: 'button', 'class': 'cbi-button cbi-button-apply' }, _('应用策略'));
		var deviceButton = E('button', { type: 'button', 'class': 'cbi-button cbi-button-apply' }, _('应用设备控制'));
		var policyInputs = E('fieldset', {}, [row(_('选择电源模式'), mode, mode.id), carOptions, timerOptions, policyButton]);
		var deviceInputs = E('fieldset', {}, [row(_('设置电源指示灯'), led, led.id),
			row(_('设置蜂鸣器'), beeper, beeper.id), deviceButton]);

		function updateControls() {
			carOptions.hidden = mode.value !== 'car';
			timerOptions.hidden = mode.value !== 'timer';
			policyInputs.disabled = busy || !editable || !current.policy || (current.policy.direct == null && !current.policy.directUnreported) ||
				!current.policy.supported || current.policy.pending;
			deviceInputs.disabled = busy || !editable || !current.device;
			deviceButton.disabled = led.value === 'keep' && beeper.value === 'keep';
			addEvent.disabled = events.length >= 12;
			refreshPolicy.disabled = refreshDevices.disabled = busy;
		}

		function addRule(rule) {
			var action = selection(null, scheduleActions);
			action.setAttribute('aria-label', _('定时动作'));
			action.value = rule.action;
			var time = E('input', { type: 'time', required: '', value: rule.time, 'aria-label': _('定时时刻') });
			var days = weekdays.map(function(label, day) {
				var check = E('input', { type: 'checkbox' });
				check.checked = (rule.days & (1 << day)) !== 0;
				return { check: check, label: E('label', { style: 'display:inline-block;margin-right:.75em' }, [check, ' ', label]) };
			});
			var remove = E('button', { type: 'button', 'class': 'cbi-button cbi-button-remove' }, _('移除规则'));
			var fields = E('div', { style: 'margin:.6em 0;padding:.5em;border:1px solid var(--border-color,#bbb)' }, [
				action, ' ', time, ' ', remove,
				E('div', { role: 'group', 'aria-label': _('重复星期') }, days.map(function(day) { return day.label; }))
			]);
			var entry = { action: action, time: time, days: days };
			remove.addEventListener('click', function() {
				events.splice(events.indexOf(entry), 1);
				fields.remove();
				addEvent.focus();
				updateControls();
			});
			events.push(entry);
			scheduleList.appendChild(fields);
			return time;
		}

		function draw(result, resetPolicy, resetDevices) {
			current = result && result.ok === true ? result : {};
			var policy = current.policy;
			mcu.textContent = current.version || _('未确认');
			currentMode.textContent = policy && modeNames[policy.mode] || _('未确认');
			if (policy && policy.confirmed && policy.directUnreported)
				currentMode.textContent = modeNames[policy.configuredMode] + ' · ' + _('直供状态未确认');
			policyError.textContent = current.policyError ? message(current.policyError) : '';
			deviceError.textContent = current.deviceError ? message(current.deviceError) : '';
			currentLed.textContent = enabledText(current.device, 'led');
			currentBeeper.textContent = enabledText(current.device, 'beeper');
			if (policy && (resetPolicy || !policyLoaded)) {
				policyLoaded = true;
				mode.value = policy.configuredMode || 'normal';
				delay.value = policy.carDelay > 0 ? policy.carDelay : (policy.configuredMode === 'car' ? 0 : 30);
				otherEvents.textContent = policy.otherEvents ?
					_('设备还有其他类型的定时规则。应用策略会用页面中的规则替换现有规则。') : '';
				events = [];
				scheduleList.replaceChildren();
				if (Array.isArray(policy.events))
					policy.events.forEach(addRule);
			}
			if (current.device && (resetDevices || !devicesLoaded)) {
				devicesLoaded = true;
				led.value = beeper.value = 'keep';
			}
			updateControls();
		}

		function run(action, resetPolicy, resetDevices) {
			if (busy)
				return;
			function showFeedback(text) {
				if (resetPolicy || !resetDevices)
					policyNotice.textContent = text;
				if (resetDevices || !resetPolicy)
					deviceNotice.textContent = text;
			}
			busy = true;
			updateControls();
			showFeedback(action ? _('正在应用并等待 MCU 确认…') : _('正在读取设备状态…'));
			var feedback = '', resetInputs = !action;
			Promise.resolve().then(function() {
				return action ? action().then(function(result) {
					if (result && result.ok === true) {
						resetInputs = true;
						feedback = resetPolicy ? _('策略已保存，MCU 已应答。') : _('设备设置已应用，读回状态一致。');
					}
					else {
						feedback = message(result && result.error);
					}
				}, function(error) {
					feedback = error && (error.code === 6 || error.ubuscode === 6) ? _('当前账户没有写入权限。') :
						_('写入请求未得到响应，请核对设备状态。');
				}) : null;
			}).then(function() {
				return status();
			}).then(function(result) {
				draw(result, resetPolicy && resetInputs, resetDevices && resetInputs);
				showFeedback(result && result.ok === true ? feedback :
					[feedback, message(result && result.error)].filter(Boolean).join(' '));
			}).catch(function() {
				draw(null, false, false);
				showFeedback([feedback, message()].filter(Boolean).join(' '));
			}).finally(function() {
				busy = false;
				updateControls();
			});
		}

		mode.addEventListener('change', updateControls);
		led.addEventListener('change', updateControls);
		beeper.addEventListener('change', updateControls);
		addEvent.addEventListener('click', function() {
			addRule({ action: 'startup', time: '', days: 127 }).focus();
			updateControls();
		});
		refreshPolicy.addEventListener('click', function() { run(null, true, false); });
		refreshDevices.addEventListener('click', function() { run(null, false, true); });
		policyButton.addEventListener('click', function() {
			var selected = mode.value, seconds = selected === 'car' ? delay.valueAsNumber : 0;
			if (selected === 'car' && (!delay.checkValidity() || !Number.isInteger(seconds))) {
				policyNotice.textContent = message('invalid_delay');
				return;
			}
			var rules = selected === 'timer' ? events.map(function(entry) {
				return {
					action: entry.action.value, time: entry.time.value,
					days: entry.days.reduce(function(mask, day, i) { return mask | (day.check.checked ? 1 << i : 0); }, 0)
				};
			}) : [];
			if (selected === 'timer' && (!rules.length || rules.some(function(rule) { return !rule.time || !rule.days; }))) {
				policyNotice.textContent = message('invalid_events');
				return;
			}
			run(function() { return applyPolicy(selected, seconds, JSON.stringify(rules)); }, true, false);
		});
		deviceButton.addEventListener('click', function() {
			var desiredLed = led.value, desiredBeeper = beeper.value;
			run(function() { return applyDevices(desiredLed, desiredBeeper); }, false, true);
		});

		var policyPanel = E('div', { 'class': 'cbi-section' }, [
			E('h3', {}, _('电源策略')), row(_('当前电源模式'), currentMode),
			row(_('MCU 固件'), mcu), refreshPolicy, policyNotice, policyError, policyInputs
		]);
		var devicePanel = E('div', { 'class': 'cbi-section' }, [
			E('h3', {}, _('指示灯与蜂鸣器')), row(_('电源指示灯状态'), currentLed),
			row(_('蜂鸣器状态'), currentBeeper), refreshDevices, deviceNotice, deviceError, deviceInputs
		]);
		run(null, true, true);
		return {
			policyNode: policyPanel,
			deviceNode: devicePanel,
			refresh: function() { run(null, false, false); }
		};
	}
});
