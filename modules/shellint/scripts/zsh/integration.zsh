# Serow shell integration (zsh): OSC 133 A/B/C/D, OSC 7, title, cursor shape; user startup files remain in charge.
'builtin' 'typeset' -g _serow_aliases=${options[aliases]}
'builtin' 'setopt' 'no_aliases'
if [[ ! -o interactive || -z "${SEROW_SHELL_INTEGRATION-}" || -n "${_serow_loaded-}" ]]; then
	'builtin' 'unset' 'SEROW_SHELL_INTEGRATION'
	options[aliases]=$_serow_aliases
	'builtin' 'unset' '_serow_aliases'
	'builtin' 'return' 0
fi
'builtin' 'typeset' -g _serow_loaded=1
'builtin' 'unset' 'SEROW_SHELL_INTEGRATION'
'builtin' 'typeset' -gi _serow_running=0

_serow_emit() {
	'builtin' 'emulate' -L zsh -o no_warn_create_global -o no_aliases
	{ 'builtin' 'print' -nr -- "$1" >/dev/tty } 2>/dev/null ||
		'builtin' 'print' -nru 1 -- "$1"
}

_serow_osc() { _serow_emit $'\e]'"$1"$'\a'; }

_serow_url() {
	'builtin' 'local' LC_ALL=C text="$1" out='' i ch hex
	if [[ $text != *[^a-zA-Z0-9/._~-]* ]]; then
		REPLY=$text
		'builtin' 'return' 0
	fi
	for (( i = 1; i <= ${#text}; i++ )); do
		ch=${text[$i]}
		case $ch in
			[a-zA-Z0-9/._~-]) out+=$ch ;;
			*) 'builtin' 'printf' -v hex '%%%02X' "'$ch"; out+=$hex ;;
		esac
	done
	REPLY=$out
}

_serow_set_title() {
	'builtin' 'local' REPLY
	'builtin' 'print' -v REPLY -n -- "${1//[[:cntrl:]]/}"
	while [[ $REPLY == *$'\n' ]]; do REPLY=${REPLY%$'\n'}; done
	_serow_osc "2;$REPLY"
}

_serow_report_cwd() {
	'builtin' 'local' REPLY
	_serow_url "$PWD"
	_serow_osc "7;file://${HOST:-localhost}$REPLY"
}

_serow_mark_prompt() {
	'builtin' 'emulate' -L zsh -o no_warn_create_global -o no_aliases
	'builtin' 'local' -a marks
	if [[ ${options[prompt_percent]} == on ]]; then
		marks=($'%{\e]133;A\a%}' $'%{\e]133;B\a%}' $'%{\e]133;A;k=s\a%}')
	else
		marks=($'\e]133;A\a' $'\e]133;B\a' $'\e]133;A;k=s\a')
	fi
	[[ $PS1 == *$marks[1]* ]] || PS1="$marks[1]$PS1"
	[[ $PS1 == *$marks[2]* ]] || PS1="$PS1$marks[2]"
	[[ $PS2 == *$marks[3]* ]] || PS2="$marks[3]$PS2"
}

_serow_command_start() {
	'builtin' 'local' fmt=$'\e]133;C;cmdline=%q\a'
	'builtin' 'local' -a args
	args=("$1")
	if [[ -n ${2-} && $2 != "$1" ]]; then
		fmt=$'\e]133;C;cmdline=%q;cmdline_expanded=%q\a'
		args+=("$2")
	fi
	{ 'builtin' 'print' -nr -f "$fmt" -- "${args[@]}" >/dev/tty } 2>/dev/null ||
		'builtin' 'print' -nru 1 -f "$fmt" -- "${args[@]}"
}

_serow_precmd() {
	'builtin' 'local' -i code=$?
	'builtin' 'emulate' -L zsh -o no_warn_create_global -o no_aliases
	if (( _serow_running )); then
		_serow_osc "133;D;$code"
	fi
	(( _serow_running = 0 ))
	_serow_report_cwd
	_serow_set_title "$PWD"
	_serow_emit $'\e[5 q'
	_serow_mark_prompt
	'builtin' 'return' 0
}

_serow_preexec() {
	'builtin' 'emulate' -L zsh -o no_warn_create_global -o no_aliases
	(( _serow_running = 1 ))
	_serow_command_start "$1" "${3-}"
	_serow_set_title "$1"
	_serow_emit $'\e[2 q'
}

_serow_chpwd() {
	'builtin' 'emulate' -L zsh -o no_warn_create_global -o no_aliases
	(( ZSH_SUBSHELL )) || _serow_report_cwd
}

'builtin' 'typeset' -ga precmd_functions preexec_functions chpwd_functions
precmd_functions=(_serow_precmd ${precmd_functions:#_serow_precmd})
preexec_functions=(${preexec_functions:#_serow_preexec} _serow_preexec)
chpwd_functions=(${chpwd_functions:#_serow_chpwd} _serow_chpwd)
_serow_mark_prompt
options[aliases]=$_serow_aliases
'builtin' 'unset' '_serow_aliases'
