# Vomit

Vomit converts Claude's token vomit into English by piping it through a local LLM. It's fully local (no telemetry) and has no external dependencies.

## Install

```sh
go install github.com/zachahn/vomit@latest
vomit init
```

## Usage

* `vomit init`. Set up connection details for the local LLM
* `vomit scrub -claude`. Replace Claude's text completely! Still have to read its insightful comments.
* Non-invasive mode
  * `vomit list`. List Claude session identifiers
  * `vomit tail [<session_identifier>]`. Translate Claude's tokens for the specified session, or follow the latest one
  * `vomit help`. See for more commands
  * You can add vomit as a Claude Code hook, which will replace Claude's output within the session. See `help`

This should work with:

* [Llama.app]
* [Ollama]
* Anything that uses the OpenAI API?

I've been using `gpt-oss:20b`.

## License

GNU GPLv3

[Llama.app]: https://github.com/ggml-org/Llama-macOS
[Ollama]: https://github.com/ollama/ollama
