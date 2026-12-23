#!/usr/bin/env bash

set -e

FPS=30
HOST=127.0.0.1
RTSP_PORT=8554

# Start mediamtx in background
echo "Starting mediamtx RTSP server..."
mediamtx &
MEDIAMTX_PID=$!
STREAM_PIDS=()

cleanup() {
  echo "Stopping..."
  kill "$MEDIAMTX_PID" "${STREAM_PIDS[@]}" 2>/dev/null || true
}
trap cleanup EXIT

# Local test patterns can be ready before MediaMTX starts listening.
deadline=$((SECONDS + 10))
until (exec 3<>"/dev/tcp/$HOST/$RTSP_PORT") 2>/dev/null; do
  if ! kill -0 "$MEDIAMTX_PID" 2>/dev/null || (( SECONDS >= deadline )); then
    echo "MediaMTX did not start on $HOST:$RTSP_PORT" >&2
    exit 1
  fi
  sleep 0.1
done

start_stream () {
  local STREAM_PATH="$1"
  local HUE="$2"
  local -a input
  if [[ -n "${SIGHTLINE_DEMO_BASE:-}" ]]; then
    input=(-stream_loop -1 -re -i "${SIGHTLINE_DEMO_BASE%/}/$STREAM_PATH.mp4")
  else
    # Give each offline feed a distinct color without fetching third-party footage.
    input=(-re -f lavfi -i "testsrc2=size=960x540:rate=$FPS,hue=h=$HUE")
  fi

  echo "Starting rtsp://$HOST:$RTSP_PORT/$STREAM_PATH"

  ffmpeg -nostdin -loglevel error \
    "${input[@]}" \
    -vf fps=$FPS \
    -c:v libx264 -preset ultrafast -tune zerolatency \
    -f rtsp \
    "rtsp://$HOST:$RTSP_PORT/$STREAM_PATH" &
  STREAM_PIDS+=("$!")
}

start_stream car_factory 0
start_stream mask_machine 90
start_stream mask_production_line 180
start_stream steel_work_production 270

echo "All streams started."
echo ""
echo "Test with:"
echo "  ffplay rtsp://$HOST:$RTSP_PORT/car_factory"
echo "  ffplay rtsp://$HOST:$RTSP_PORT/mask_machine"
echo "  ffplay rtsp://$HOST:$RTSP_PORT/mask_production_line"
echo "  ffplay rtsp://$HOST:$RTSP_PORT/steel_work_production"

wait
