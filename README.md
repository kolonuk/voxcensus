# Voxcensus

Voxcensus listens to a recording, works out how many people are talking, and saves short clips of each one with a transcript. Use it to build a library of voice samples, for example reference clips for a text-to-speech or voice-cloning tool.

You give it a video link or an audio file. It separates the voices, shows you a few samples of each, and files the ones you pick under a name. It runs as a single Docker container with a web page, and everything stays on your machine.

![A recording with its voices found](docs/recording.png)

## Quick start

You need Docker. Run:

```sh
docker run -d --name voxcensus \
  -p 8091:8091 \
  -v voxcensus-data:/data \
  -v "$PWD/voices:/voices" \
  ghcr.io/kolonuk/voxcensus:latest
```

Open <http://localhost:8091>. The first start downloads about 30 MB of speech libraries, and the page shows a progress bar while it does. You can add recordings in the meantime and they will wait in the queue.

Your clips end up in the `voices` folder next to where you ran the command.

Or with Docker Compose:

```yaml
services:
  voxcensus:
    image: ghcr.io/kolonuk/voxcensus:latest
    ports: ["8091:8091"]
    volumes:
      - voxcensus-data:/data   # database, downloads and working files
      - ./voices:/voices       # your voice library, one folder per voice
      # - /path/to/videos:/host:ro   # optional: pick files that are already on this machine
    restart: unless-stopped
volumes:
  voxcensus-data:
```

## Using it

**1. Add a recording.** Open **Add** and paste a link, upload a file, or pick one from a folder on the server (this needs the `/host` volume above). A message with a link to the queue entry appears, and the form clears so you can add another.

![The Add page, with a message after adding a link](docs/add.png)

**2. Wait for it.** The **Queue** page shows what is running and what is waiting. You can cancel an item or move it to the front. Finished and failed items stay in the history, and each one has a log. If the container restarts, unfinished work carries on afterwards.

![The queue with its history](docs/queue.png)

**3. Listen.** When a recording is ready, each voice it found has a "Play all" button and a few samples. The tags show which voices in your library it sounds most like, and **All voices** lists them all with a percentage.

**4. Fix the split if needed.** If one voice contains two people, lower the cutoff and press **Split more**. If one person ended up as several voices, raise it and press **Merge more**. Clips you have already filed stay filed.

**5. File it.** Choose an existing voice or type a new name, untick any clips you don't want, and press **Add to library**. Clips you have already added are shaded green, so you can come back to a recording later.

**6. Tidy up.** Open a voice in the **Library** to hear all its clips. Each shows how well it matches the rest. Tick clips to move them to another voice or delete them.

![A voice in the library](docs/voice.png)

The page follows your device's light or dark setting, and there is a button to switch.

Clear speech with no music behind it gives the best clips. A few minutes of one person is plenty.

## What you get

```
voices/
  Some Name/
    20260101-j3-0001234.wav   # 24 kHz mono, normalised, with a short silence at the end
    20260101-j3-0001234.txt   # the words in the clip
```

Clips are 3 to 12 seconds long. You can download a voice as a zip from its page.

## GPU or CPU

By default the speech models run on the CPU, which works everywhere. If you have an NVIDIA GPU you can use it instead:

```sh
docker run -d --name voxcensus --gpus all -e PROVIDER=cuda \
  -p 8091:8091 -v voxcensus-data:/data -v "$PWD/voices:/voices" \
  ghcr.io/kolonuk/voxcensus:latest
```

This needs an NVIDIA driver and the [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/) on the host. The first start downloads a few GB of CUDA libraries into the data volume.

If the GPU libraries can't be downloaded or the GPU can't be used, Voxcensus logs the reason and uses the CPU. The footer of each page says which one is running.

A GPU isn't always faster. A 16-minute recording took about the same time on a 12-core CPU as on a mid-range GPU, because much of the work isn't done on the GPU. It helps most on machines with few CPU cores.

## Settings

Set these as environment variables.

| Variable | Default | What it does |
|---|---|---|
| `PORT` | `8091` | Port the web page listens on |
| `PROVIDER` | `cpu` | `cpu` or `cuda` |
| `DATA_DIR` | `/data` | Database, downloads and working files |
| `VOICES_DIR` | `/voices` | The voice library |
| `HOST_ROOT` | `/host` | Folder offered by "choose a file on the server" |
| `MAX_MINUTES` | `180` | Longest recording that will be downloaded |
| `DIARIZE_THRESHOLD_PERCENT` | `60` | Starting voice cutoff for new recordings. Lower finds more voices. Each recording can be re-run with its own cutoff |
| `GAP_JOIN_MS` | `1500` | Pauses up to this long stay inside one clip. Raise it for slow speakers |
| `UI_USER`, `UI_PASSWORD` | unset | Set both to require a login (HTTP basic auth) |

There is no login unless you set one. Run Voxcensus on a network you trust, or put it behind a reverse proxy that handles sign-in. Don't expose it directly to the internet.

## Good to know

- Transcripts are English only.
- Downloads use [yt-dlp](https://github.com/yt-dlp/yt-dlp), which is updated each time the container starts because sites change often. If a link fails, restart the container, or download the video yourself and upload it.
- Only keep voices of people who are happy for them to be copied.

## How it works

Voices are separated with a pyannote segmentation model and grouped using a WeSpeaker voice-embedding model, both run with [sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx). Whisper `small.en` writes the transcripts.

A voice's profile is the average of its clips' voice vectors, so comparing a new voice against the whole library is instant. Clips where another voice talks over, and clips that sound unlike the rest of their voice (music, noise), are dropped.

## Building

```sh
docker build -t voxcensus .
```

The tests run as part of the build. To see how a recording would be split without using the web page:

```sh
docker run --rm -v voxcensus-data:/data -v "$PWD:/in:ro" voxcensus -diagnose /in/recording.mp4
```

## Licence

MIT. See `LICENSE`.
