# Vomit

Vomit turns Claude's mess of tokens into something that resembles English by forwarding its messages to a local LLM.

Fully local, zero dependencies. Let Claude be the Claude it's trained to be. We can't change it.

## Install

```sh
go install github.com/zachahn/vomit@latest
```

## Usage

* `vomit help`. This doc might be out of date, the help docs are probably better
* `vomit init`. Set up a connection details for the local LLM
* `vomit list`. List Claude session identifiers
* `vomit tail <session_identifier>`.

This should work with:

* [Llama.app]
* [Ollama]
* Anything that uses the OpenAI API?

I've been using `gpt-oss:20b`.

## License

GNU GPLv3

[Llama.app]: https://github.com/ggml-org/Llama-macOS
[Ollama]: https://github.com/ollama/ollama
