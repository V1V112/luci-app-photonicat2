#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
unset selected_enabled
board='ariaboard,photonicat2'
command=('not-started')
environment=()

board_name() { printf '%s\n' "$board"; }
config_load() { :; }
config_get_bool() {
  case "$3" in
    enabled) printf -v "$1" '%s' "${selected_enabled:-$4}" ;;
    movement_wake) printf -v "$1" '%s' "${selected_movement_wake:-$4}" ;;
    *) return 1 ;;
  esac
}
config_get() {
  local fallback="$1-test"
  case "$1" in
    dimmer_time_on_dc) fallback=25 ;;
    dimmer_time_on_battery) fallback=8 ;;
  esac
  printf -v "$1" '%s' "$fallback"
}
procd_open_instance() { :; }
procd_close_instance() { :; }
procd_set_param() {
  local param="$1"
  shift
  case "$param" in
    command) command=("$@") ;;
    env) environment=("$@") ;;
  esac
}

[[ $(<pcat2-display-mini/files/pcat2-display-mini.config) == *"option enabled '1'"* ]]
. pcat2-display-mini/files/pcat2-display-mini.init
display_start=$START
start_service
[[ "${command[*]}" == '/usr/bin/pcat2_mini_display -spi-mhz 6' ]]
expected=(
  'PCAT2_MODEM_SOURCE=mt5700m'
  'PCAT2_MIN_BRIGHTNESS=min_brightness-test' 'PCAT2_MAX_BRIGHTNESS=max_brightness-test'
  'PCAT2_SHOW_SMS=show_sms-test' 'PCAT2_SMS_LIMIT=sms_limit-test'
  'PCAT2_PING_SITE0=ping_site0-test' 'PCAT2_PING_TYPE0=ping_type0-test'
  'PCAT2_PING_SITE1=ping_site1-test' 'PCAT2_PING_TYPE1=ping_type1-test'
  'PCAT2_COLOR_THEME=color_theme-test' 'PCAT2_WAKE_ON_MOVEMENT=1'
  'PCAT2_DIMMER_TIME_ON_BATTERY=8' 'PCAT2_DIMMER_TIME_ON_DC=25'
  'PCAT2_IDLE_REFRESH_SECONDS=idle_refresh-test'
)
[[ "${expected[*]}" == "${environment[*]}" ]]
selected_movement_wake=0
start_service
[[ "${environment[*]}" == *' PCAT2_WAKE_ON_MOVEMENT=0 '* ]]
selected_enabled=0
command=('not-started')
start_service
[[ "${command[*]}" == 'not-started' ]]

[[ $(<pcat-manager/files/pcat-manager.config) == *"option enabled '1'"* ]]
. pcat-manager/files/pcat-manager.init
[[ "$START" -lt "$display_start" ]]
unset selected_enabled
start_service
[[ "${command[*]}" == '/usr/bin/pcat-manager --pmu-only' ]]
selected_enabled=0
command=('not-started')
start_service
[[ "${command[*]}" == 'not-started' ]]
unset selected_enabled
board='widora,mangopi-m28c'
start_service
[[ "${command[*]}" == 'not-started' ]]
printf 'Photonicat 2 service startup settings passed\n'
