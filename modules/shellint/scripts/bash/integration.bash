# Serow shell integration (bash): sources the user's startup files itself, then reports OSC 133 A/B/C/D, OSC 7, title and cursor shape.
[[ $- == *i* ]] || return
[[ -n ${SEROW_SHELL_INTEGRATION-} ]] || return
[[ -n ${_serow_loaded-} ]] && return
_serow_loaded=1
_serow_no_rc=${SEROW_BASH_NO_RC-}
_serow_no_profile=${SEROW_BASH_NO_PROFILE-}
_serow_rc=${SEROW_BASH_RCFILE-}
_serow_hist_unexport=${SEROW_BASH_UNEXPORT_HISTFILE-}
\builtin unset SEROW_SHELL_INTEGRATION SEROW_BASH_NO_RC SEROW_BASH_NO_PROFILE SEROW_BASH_RCFILE SEROW_BASH_UNEXPORT_HISTFILE ENV
[[ -n $_serow_hist_unexport ]] && \builtin export -n HISTFILE 2>/dev/null

_serow_sourceable() { [[ -f $1 && -r $1 ]]; }
if \builtin shopt -q login_shell; then
	if [[ -z $_serow_no_profile ]]; then
		_serow_sourceable /etc/profile && \builtin source /etc/profile
		for _serow_f in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
			if _serow_sourceable "$_serow_f"; then
				\builtin source "$_serow_f"
				break
			fi
		done
	fi
else
	if [[ -z $_serow_no_rc ]]; then
		for _serow_f in /etc/bash.bashrc /etc/bashrc /etc/bash/bashrc; do
			if _serow_sourceable "$_serow_f"; then
				\builtin source "$_serow_f"
				break
			fi
		done
		[[ -n $_serow_rc ]] || _serow_rc="$HOME/.bashrc"
		_serow_sourceable "$_serow_rc" && \builtin source "$_serow_rc"
	fi
fi
\builtin unset -f _serow_sourceable
\builtin unset _serow_f _serow_no_rc _serow_no_profile _serow_rc _serow_hist_unexport
\builtin set +o posix

_serow_aliases=-u
\builtin shopt -q expand_aliases && _serow_aliases=-s
\builtin shopt -u expand_aliases

_serow_running=0
_serow_state=0
_serow_seen=0
_serow_in_prompt=0
_serow_status=$?
_serow_bar=$'\e[5 q'
_serow_block=$'\e[2 q'

_serow_emit() { { \builtin printf '%s' "$1" > /dev/tty; } 2>/dev/null || \builtin printf '%s' "$1"; }
_serow_osc() { _serow_emit $'\e]'"$1"$'\a'; }

_serow_url() {
	\builtin local LC_ALL=C text="$1" out='' i ch hex
	for (( i = 0; i < ${#text}; i++ )); do
		ch=${text:i:1}
		case $ch in
			[a-zA-Z0-9/._~-]) out+=$ch ;;
			*) \builtin printf -v hex '%%%02X' "'$ch"; out+=$hex ;;
		esac
	done
	\builtin printf '%s' "$out"
}

_serow_set_title() {
	\builtin local t="${1//[[:cntrl:]]/}"
	_serow_osc "2;$t"
}

_serow_report_cwd() {
	_serow_osc "7;file://${HOSTNAME:-localhost}$(_serow_url "$PWD")"
}

_serow_mark_prompt() {
	\builtin local a=$'\e]133;A\a' b=$'\e]133;B\a' c=$'\e]133;A;k=s\a'
	[[ $PS1 == *"$a"* ]] || PS1="\[$a\]$PS1"
	[[ $PS1 == *"$b"* ]] || PS1="$PS1\[$b\]"
	[[ $PS2 == *"$c"* ]] || PS2="\[$c\]$PS2"
}

_serow_command_start() {
	\builtin local fmt=$'\e]133;C;cmdline=%q\a'
	\builtin local -a a
	a=("$1")
	if [[ -n ${2-} && ${2-} != "$1" ]]; then
		fmt=$'\e]133;C;cmdline=%q;cmdline_expanded=%q\a'
		a+=("$2")
	fi
	{ \builtin printf "$fmt" "${a[@]}" > /dev/tty; } 2>/dev/null || \builtin printf "$fmt" "${a[@]}"
}

_serow_last_line() {
	\builtin local last line
	last=$(HISTTIMEFORMAT= \builtin history 1 2>/dev/null)
	line=${last#"${last%%[![:space:]]*}"}
	line=${line#* }
	line=${line#"${line%%[![:space:]]*}"}
	if [[ -n $line ]]; then \builtin printf '%s' "$line"; else \builtin printf '%s' "$1"; fi
}

_serow_expand_alias() {
	\builtin local line="$1" lead rest word val
	\builtin shopt -q expand_aliases || return 0
	lead=${line%%[![:space:]]*}
	rest=${line#"$lead"}
	word=${rest%%[[:space:]\;\&\|\(\)\<\>]*}
	[[ -n $word && $word != *[\'\"\\\$\`]* ]] || return 0
	[[ $word != *=* ]] || return 0
	val=$(alias -- "$word" 2>/dev/null) || return 0
	\builtin eval "val=${val#*=}"
	\builtin printf '%s%s%s' "$lead" "$val" "${rest#"$word"}"
}

_serow_debug() {
	\builtin local cmd="${BASH_COMMAND-}"
	case $cmd in
		_serow_*|_serow_status=*|_serow_in_prompt=*) return 0 ;;
	esac
	[[ ${_serow_in_prompt:-0} == 1 ]] && return 0
	[[ ${_serow_state:-0} == 0 ]] || return 0
	_serow_state=1
	_serow_running=1
	\builtin local line expanded
	line=$(_serow_last_line "$cmd")
	expanded=$(_serow_expand_alias "$line")
	_serow_command_start "$line" "$expanded"
	_serow_set_title "$line"
	_serow_emit "$_serow_block"
	return 0
}

_serow_prompt() {
	\builtin local code="${_serow_status:-0}"
	if [[ ${_serow_seen:-0} == 1 && ${_serow_running:-0} == 1 ]]; then
		_serow_osc "133;D;$code"
	fi
	_serow_running=0
	_serow_state=0
	_serow_in_prompt=0
	_serow_seen=1
	_serow_report_cwd
	_serow_set_title "$PWD"
	_serow_emit "$_serow_bar"
	_serow_mark_prompt
	\builtin return 0
}

_serow_status=$?
if [[ -z ${PROMPT_COMMAND[*]-} ]]; then
	PROMPT_COMMAND='_serow_status=$?;_serow_in_prompt=1;\_serow_prompt'
elif [[ $(builtin declare -p PROMPT_COMMAND 2>/dev/null) == 'declare -a '* ]]; then
	PROMPT_COMMAND=("_serow_status=\$?" "_serow_in_prompt=1" "${PROMPT_COMMAND[@]}" '\_serow_prompt')
else
	PROMPT_COMMAND="_serow_status=\$?;_serow_in_prompt=1;${PROMPT_COMMAND}"$'\n'"_serow_prompt"
fi
_serow_mark_prompt
if [[ $_serow_aliases == -s ]]; then
	\builtin shopt -s expand_aliases
else
	\builtin shopt -u expand_aliases
fi
\builtin trap '_serow_debug' DEBUG
