# Sourced by zsh as $ZDOTDIR/.zshenv when the terminal installed its shell integration; puts the user's ZDOTDIR back, reads the user's .zshenv, then loads the integration.
if [[ -n "${SEROW_ORIG_ZDOTDIR+x}" ]]; then
	'builtin' 'export' ZDOTDIR="$SEROW_ORIG_ZDOTDIR"
	'builtin' 'unset' 'SEROW_ORIG_ZDOTDIR'
else
	'builtin' 'unset' 'ZDOTDIR'
fi
{
	'builtin' 'typeset' _serow_zshenv=${ZDOTDIR-~}"/.zshenv"
	[[ ! -r "$_serow_zshenv" ]] || 'builtin' 'source' '--' "$_serow_zshenv"
} always {
	if [[ -o interactive && -n "${SEROW_SHELL_INTEGRATION-}" ]]; then
		'builtin' 'typeset' _serow_dir="${${(%):-%x}:A:h}"
		[[ ! -r "$_serow_dir/integration.zsh" ]] ||
			'builtin' 'source' '--' "$_serow_dir/integration.zsh"
	fi
	'builtin' 'unset' '_serow_zshenv' '_serow_dir'
}
