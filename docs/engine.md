# Answers and read aloud

## Ryoni

Open **Ryoni → Settings → Oni Helper** or run `oni-helper settings`. Pick a model under Pi (recommended) or OMP. This requires a Ryoni build with the Oni Helper settings page and runner. Connect your provider in that harness first. Use **Open Helper** to try it. The choice persists through disabling or restarting Oni and does not change defaults for ordinary chats or bots.

The helper stores the harness, provider and model IDs alongside its switches in `~/.config/oni-helper/settings.json`. `oni-helper preferences` prints these preferences without text or credentials. On send, the runner checks the active model, uses an ephemeral session without tools, and streams the answer back. Your chosen provider receives the question, included selection or screen image and context for follow-ups. Changing the destination ends the current conversation. An unavailable model stops the request without trying a different provider.

## Standalone server

With no Ryoni model chosen, you can connect directly to an OpenAI-compatible Chat Completions endpoint. The following environment settings only control this direct connection.

Use a model already available on your server. The following example assumes a model named `my-model` on the default local endpoint. Replace that name with the exact model ID.

1. Create or edit `~/.config/oni-helper/model.env` and restrict access to your account. The service reads this file at startup.
2. Set the model and, if your server uses another address, its API base URL.

   ```ini
   ONI_HELPER_MODEL=my-model
   ONI_HELPER_BASE_URL=http://127.0.0.1:11434/v1
   ```

3. Run `systemctl --user restart oni-helper.service`. Select a short phrase, press **Super + Alt + Space** and ask a question.

The engine appends `/chat/completions` to the API base URL. Opening the menu makes no network request. Only an action or a submitted question contacts the server. If a request fails, check the model ID and whether the server is listening. Starting `oni-helper serve` directly uses the same variables from your process environment.

### Remote servers

A remote model receives your question, the selection and its site host for browser selections. The **Page** chip adds the page title and address without the query or fragment. Oni never attaches a desktop window title. Images are included only when attached. Follow-ups send the previous turns. To opt in, set an HTTPS API base URL, the model ID and `ONI_HELPER_ALLOW_REMOTE=1`. This also applies to servers on your LAN. If your server requires a bearer token, supply it through `ONI_HELPER_API_KEY` in the private environment file. Keep it out of the URL, shell history and Git. Use file mode `0600`.

The helper uses one endpoint, refuses redirects, skips proxy environment variables and makes no tool calls. Chat history lives in the running service. Only the actions and excerpts you explicitly save go to `$XDG_DATA_HOME/oni-helper/` (normally `~/.local/share/oni-helper/`). Excerpts can contain sensitive text.

## Speech

Read aloud uses `piper-tts`, an installed voice and a local audio player. The player can be `pw-play`, `pw-cat`, `paplay` or `aplay`. A voice consists of a `.onnx` model and a matching `.onnx.json` file in a `piper-voices` directory under an XDG data directory, such as `~/.local/share/piper-voices/` or `/usr/share/piper-voices/`. The standalone service only offers local voices.
