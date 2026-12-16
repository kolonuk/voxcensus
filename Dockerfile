# Voxcensus: finds the voices in a recording and keeps clips of each.
#
#   docker build -t voxcensus .
#
# The native speech libraries (CPU or CUDA) are not in the image. The first start
# downloads the set matching PROVIDER into the data volume.
# Stages: fetch models and yt-dlp, build and test, assemble the image.

FROM debian:bookworm-slim AS models
RUN apt-get update && apt-get install -y --no-install-recommends curl bzip2 ca-certificates \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /tmp/m
RUN mkdir -p /models/segmentation /models/embedding /models/whisper \
 && curl -fsSL https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-segmentation-models/sherpa-onnx-pyannote-segmentation-3-0.tar.bz2 | tar xj \
 && cp sherpa-onnx-pyannote-segmentation-3-0/model.onnx /models/segmentation/model.onnx \
 && curl -fsSL -o /models/embedding/model.onnx https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/wespeaker_en_voxceleb_resnet34.onnx \
 && curl -fsSL https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-small.en.tar.bz2 | tar xj \
 && cp sherpa-onnx-whisper-small.en/small.en-encoder.int8.onnx /models/whisper/encoder.onnx \
 && cp sherpa-onnx-whisper-small.en/small.en-decoder.int8.onnx /models/whisper/decoder.onnx \
 && cp sherpa-onnx-whisper-small.en/small.en-tokens.txt /models/whisper/tokens.txt \
 && curl -fsSL -o /yt-dlp https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux \
 && chmod +x /yt-dlp

FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY cmd ./cmd
# Only the worker links against the speech libraries; they are needed here to compile it.
RUN LIBS="$(go list -m -f '{{.Dir}}' github.com/k2-fsa/sherpa-onnx-go-linux)/lib/x86_64-unknown-linux-gnu" \
 && export LD_LIBRARY_PATH="$LIBS" \
 && CGO_ENABLED=0 go vet . && CGO_ENABLED=0 go test . \
 && go vet ./cmd/worker \
 && mkdir -p /out \
 && CGO_ENABLED=0 go build -trimpath -o /out/voxcensus . \
 && CGO_ENABLED=1 go build -trimpath -o /out/voxcensus-worker ./cmd/worker

# The container runs as root so that existing mounted /data and /voices folders keep working.
FROM debian:bookworm-slim
RUN apt-get update && apt-get -y upgrade && apt-get install -y --no-install-recommends ffmpeg ca-certificates curl \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /out/voxcensus /out/voxcensus-worker /usr/local/bin/
COPY --from=models /models /models
COPY --from=models /yt-dlp /usr/local/bin/yt-dlp
EXPOSE 8091
ENTRYPOINT ["/usr/local/bin/voxcensus"]
