# Serow shell integration (fish): reports OSC 133 A/B/C/D, OSC 7, title and cursor shape once the user's configuration has run.
if set -q SEROW_FISH_DIR
	set --local serow_dir "$SEROW_FISH_DIR"
	set --erase SEROW_FISH_DIR
	if set -q XDG_DATA_DIRS
		set --local kept
		for dir in (string split : -- "$XDG_DATA_DIRS")
			test -n "$dir"; or continue
			test "$dir" = "$serow_dir"; and continue
			set --append kept "$dir"
		end
		if test (count $kept) -gt 0
			set --global --export XDG_DATA_DIRS (string join : -- $kept)
		else
			set --erase --global XDG_DATA_DIRS
		end
	end
end
status is-interactive; or return 0
test -n "$SEROW_SHELL_INTEGRATION"; or return 0
test -n "$__serow_loaded"; and return 0
set --global __serow_loaded 1
set --erase SEROW_SHELL_INTEGRATION

function __serow_printf --description "Writes a sequence straight to the terminal"
	printf $argv > /dev/tty 2> /dev/null; or printf $argv
end

function __serow_url --description "Percent-encodes a path"
	string replace -a '%2F' / -- (string escape --style=url -- "$argv[1]")
end

function __serow_title --description "Sets the window title"
	__serow_printf '\e]2;%s\a' (string replace -ra '[\x00-\x1F\x7F]' '' -- "$argv[1]")
end

function __serow_report_cwd --description "Reports the working directory"
	__serow_printf '\e]7;file://%s%s\a' $hostname (__serow_url "$PWD")
end

function __serow_cwd_changed --on-variable PWD --description "Reports a change of the working directory"
	__serow_report_cwd
end

function __serow_prompt_start --description "Marks the start of a prompt"
	__serow_printf '\e]133;A\a'
	__serow_report_cwd
	__serow_title "$PWD"
	__serow_printf '\e[5 q'
end

function __serow_prompt_end --description "Marks the end of a prompt"
	__serow_printf '\e]133;B\a'
end

function __serow_preexec --on-event fish_preexec --description "Marks the start of a command's output"
	__serow_printf '\e]133;C;cmdline_url=%s\a' (string escape --style=url -- "$argv[1]")
	__serow_title "$argv[1]"
	__serow_printf '\e[2 q'
end

function __serow_postexec --on-event fish_postexec --description "Reports how a command ended"
	set --local code $status
	__serow_printf '\e]133;D;%s\a' $code
end

function __serow_wrap_prompt --on-event fish_prompt --description "Wraps the prompt in OSC 133 marks"
	set -q __serow_original_prompt; and return 0
	functions -q fish_prompt; or return 0
	functions -c fish_prompt __serow_original_prompt
	function fish_prompt
		__serow_prompt_start
		__serow_original_prompt
		__serow_prompt_end
	end
end
