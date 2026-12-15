# Answers and read aloud

The bubble, selection menu, saved actions, excerpts and local speech work without configuring a model. To get answers, choose a model served by an OpenAI-compatible Chat Completions endpoint.

## Local model

Use a model already available on your server. The following example assumes a model named `my-model` on the default local endpoint. Replace that name with the exact model ID.

1. Create or edit `~/.config/oni-helper/model.env` and restrict access to your account. The service reads this file at startup.
2. Set the model and, if your server uses another address, its API base URL.

   ```ini
   ONI_HELPER_MODEL=my-model
   ONI_HELPER_BASE_URL=http://127.0.0.1:11434/v1
   ```

3. Run `systemctl --user restart oni-helper.service`. Select a short phrase, tap Right Alt three times and ask a question.

The engine appends `/chat/completions` to the API base URL. Auto uses the configured model. Opening the menu makes no network request. Only an action or a submitted question contacts the server. If a request fails, check the model ID and whether the server is listening. Starting `oni-helper serve` directly uses the same variables from your process environment.

## Remote models

A remote model receives your question, the selection and its context, including any supplied page title, address and images. Follow-ups send the previous turns. To opt in, set an HTTPS API base URL, the model ID and `ONI_HELPER_ALLOW_REMOTE=1`. This also applies to servers on your LAN. If your server requires a bearer token, supply it through `ONI_HELPER_API_KEY` in the private environment file. Keep it out of the URL, shell history and Git. Use file mode `0600`.

The helper uses one endpoint, refuses redirects, skips proxy environment variables and makes no tool calls. Chat history lives in the running service. Only the actions and excerpts you explicitly save go to `$XDG_DATA_HOME/oni-helper/` (normally `~/.local/share/oni-helper/`). Excerpts can contain sensitive text.

## Speech

Read aloud uses `piper-tts`, an installed voice and a local audio player. The player can be `pw-play`, `pw-cat`, `paplay` or `aplay`. A voice consists of a `.onnx` model and a matching `.onnx.json` file in a `piper-voices` directory under an XDG data directory, such as `~/.local/share/piper-voices/` or `/usr/share/piper-voices/`. The standalone service only offers local voices.
