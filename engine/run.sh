#!/usr/bin/env bash
set -euo pipefail

SESSION="engine"
PROJECT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
UV_ENV_FILE="$PROJECT_DIR/.env"
LOG_DIR="$PROJECT_DIR/logs"
# Both Bun and Python use engine/.env. Check it before replacing a running session.
if [[ ! -r "$UV_ENV_FILE" ]]; then
  echo "Create engine/.env from engine/.env.example and set WORKER_SECRET." >&2
  exit 1
fi
(
  source "$UV_ENV_FILE"
  : "${WORKER_SECRET:?Set WORKER_SECRET in engine/.env}"
)
mkdir -p "$LOG_DIR"

tmux kill-session -t "$SESSION" 2>/dev/null || true

# distributor
tmux new-session -d -s "$SESSION" -n distributor -c "$PROJECT_DIR" \
  "bash -lc 'bun run index.ts |& tee \"$LOG_DIR/distributor.log\"'"

start_py_worker () {
  local WIN="$1"
  local CMD="$2"

  tmux new-window -d -t "$SESSION" -n "$WIN" -c "$PROJECT_DIR/py" \
    "bash -lc 'set -a; source \"$UV_ENV_FILE\"; set +a; $CMD |& tee \"$LOG_DIR/$WIN.log\"'"
}

start_py_worker "worker_embedding" \
  "WORKER_TYPE=embedding MAX_LATENCY_MS=5000 uv run python -m worker_embedding"

start_py_worker "worker_vlm" \
  "WORKER_TYPE=vlm MAX_LATENCY_MS=5000 MAX_BATCH_SIZE=32 uv run python -m worker_vlm"

start_py_worker "worker_caption_moondream" \
  "WORKER_TYPE=caption MAX_LATENCY_MS=5000 MAX_BATCH_SIZE=1 uv run python -m worker_caption_moondream"

start_py_worker "worker_fast_embedding" \
  "WORKER_TYPE=fast_embedding MAX_LATENCY_MS=200 uv run python -m worker_embedding"

start_py_worker "worker_object_detection" \
  "WORKER_TYPE=object_detection MAX_LATENCY_MS=300 MAX_BATCH_SIZE=64 uv run python -m worker_object_detection"

start_py_worker "worker_llm_fast" \
  "WORKER_TYPE=llm_fast MAX_LATENCY_MS=200 uv run python -m worker_llm"

start_py_worker "worker_motion_energy" \
  "WORKER_TYPE=motion_energy MAX_LATENCY_MS=300 uv run python -m worker_motion_energy"

start_py_worker "worker_segmentation" \
  "WORKER_TYPE=segmentation MAX_LATENCY_MS=500 uv run python -m worker_segmentation_image"

tmux select-window -t "$SESSION:distributor"
echo "Attaching to tmux session '$SESSION'. To detach: Ctrl+B then D."
tmux attach -t "$SESSION"
