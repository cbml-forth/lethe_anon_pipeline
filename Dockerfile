# syntax=docker/dockerfile:1.19.0
FROM debian:trixie-slim
LABEL org.opencontainers.image.vendor="CBML, FORTH-ICS"
LABEL vendor="CBML, FORTH-ICS"
LABEL org.opencontainers.image.url="https://github.com/cbml-forth/lethe_anon_pipeline"
LABEL org.opencontainers.image.description="LETHE Dicom Anonymization pipeline"
LABEL description="LETHE Dicom Anonymization pipeline"
LABEL org.opencontainers.image.licenses="EUPL-1.2"

COPY --from=ghcr.io/astral-sh/uv:0.9.3 /uv /uvx /bin/

RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install ccache build-essential tesseract-ocr ffmpeg libsm6 libxext6 default-jdk --no-install-recommends -y \
    && rm -rf /var/lib/apt/lists/* \
    && tesseract -v

WORKDIR /app

# Download dependencies as a separate step to take advantage of Docker's caching.
# Leverage a cache mount to /root/.cache/uv to speed up subsequent builds.

# Copy the lockfile and `pyproject.toml` into the image
COPY uv.lock pyproject.toml .python-version /app/

ENV UV_CACHE_DIR=/root/.cache/uv
ENV UV_LINK_MODE=copy
ENV UV_COMPILE_BYTECODE=1
# Install uv's managed Python interpreter outside /root (which is only readable
# by root), so that the container can also run as a non-root user, e.g.
#   docker run --user "$(id -u):$(id -g)" ...
# and the files it writes to the bind mounts are owned by that user.
ENV UV_PYTHON_INSTALL_DIR=/opt/uv/python
RUN --mount=type=cache,target=/root/.cache/uv \
    --mount=type=bind,source=uv.lock,target=uv.lock \
    --mount=type=bind,source=pyproject.toml,target=pyproject.toml \
    uv sync --locked --no-install-project --no-dev --no-editable

ENV PATH=/app/.venv/bin:$PATH
# Keeps Python from buffering stdout and stderr to avoid situations where
# the application crashes without emitting any logs due to buffering.
ENV PYTHONUNBUFFERED=1
# Keep model caches out of /root for the same reason. PaddleX also writes
# lock/temp files next to its models at run time, so these stay writable.
ENV PADDLE_PDX_CACHE_HOME=/opt/paddlex \
    HF_HOME=/opt/huggingface \
    MPLCONFIGDIR=/tmp/matplotlib

# Copy the project into the image
COPY . /app

# Install the project itself (editable: the code locates ctp/ and db/
# relative to /app/src). Using the cache mount keeps uv's cache out of the image.
RUN --mount=type=cache,target=/root/.cache/uv \
    uv sync --locked --no-dev

## Bootstrap PaddleOCR to include the configured models:
RUN python -c 'from lethe.paddle_ocr import PresidioPaddleOCR; PresidioPaddleOCR(config_file="PaddleOCR.yaml")' \
    && mkdir -p /opt/paddlex /opt/huggingface \
    && chmod -R a+rwX /opt/paddlex /opt/huggingface

# The image can run as any user (docker run --user "$(id -u):$(id -g)" ...),
# so that output files are owned by that user. Launchers such as lethe-tui
# rely on this label; only set it while that stays true.
LABEL org.lethe.supports-non-root="true"

# Run the application
ENTRYPOINT ["python", "-m", "lethe"]
