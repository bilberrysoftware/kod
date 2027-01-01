# Shell completion

Kod can generate completion scripts for bash, zsh, fish and PowerShell. The scripts are written to standard output only; Kod never writes to your shell profile or home directory automatically and makes no network calls.

The generated bash script uses the bash-completion package's helper functions. Install your distribution's `bash-completion` package if `_get_comp_words_by_ref` is not already available in interactive bash sessions.

## Bash

Load completion in the current shell:

```shell
source <(kod completion bash)
```

Install it for future interactive sessions (choose the directory your bash-completion package uses):

```shell
mkdir -p ~/.local/share/bash-completion/completions
kod completion bash > ~/.local/share/bash-completion/completions/kod
```

On macOS with Homebrew bash-completion, use `$(brew --prefix)/etc/bash_completion.d/kod` or your bash-completion user directory instead.

To disable descriptions in the completion menu:

```shell
kod completion bash --no-descriptions
```

The generated script uses Cobra's bash completion V2 protocol and calls `kod __complete` when completing; keep the `kod` binary on `PATH`.

## zsh

```shell
source <(kod completion zsh)
```

Or write the script to a directory in your `fpath` yourself. Use `--no-descriptions` to omit descriptions.

## fish

```shell
kod completion fish | source
```

Or write the script to your fish completions directory yourself. Use `--no-descriptions` to omit descriptions.

## PowerShell

```powershell
kod completion powershell | Out-String | Invoke-Expression
```

Or write the script to a PowerShell profile script yourself. Use `--no-descriptions` to omit descriptions.

## Validation and help

An unsupported shell name or extra argument exits non-zero with a clear error. `kod completion --help` lists the supported shells and examples. The generated bash script can be checked with `bash -n`.
