# Linux build environment for centurion release archives: libcurl's
# development package (centurion links the system's libcurl), clang, libc++,
# libunwind, and clang-format and clang-tidy (centurion configures with them)
# from apt.llvm.org, CMake from Kitware's release, Ninja. Built for
# linux/arm64 and linux/amd64 by `make toolchain-image`; the pins are in
# ../versions.env and passed as build arguments.
ARG UBUNTU_IMAGE=ubuntu:24.04
FROM ${UBUNTU_IMAGE}

ARG TARGETARCH
ARG LLVM_MAJOR
ARG CMAKE_VERSION
ARG CMAKE_SHA256_AARCH64
ARG CMAKE_SHA256_X86_64

ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update \
 && apt-get install -y --no-install-recommends \
      ca-certificates curl gnupg git ninja-build python3 binutils file xz-utils make libcurl4-openssl-dev \
 && curl -fsSL https://apt.llvm.org/llvm-snapshot.gpg.key | gpg --dearmor -o /usr/share/keyrings/llvm.gpg \
 && echo "deb [signed-by=/usr/share/keyrings/llvm.gpg] http://apt.llvm.org/noble/ llvm-toolchain-noble-${LLVM_MAJOR} main" \
      > /etc/apt/sources.list.d/llvm.list \
 && apt-get update \
 && apt-get install -y --no-install-recommends \
      clang-${LLVM_MAJOR} clang-tools-${LLVM_MAJOR} lld-${LLVM_MAJOR} llvm-${LLVM_MAJOR} \
      clang-format-${LLVM_MAJOR} clang-tidy-${LLVM_MAJOR} \
      libc++-${LLVM_MAJOR}-dev libc++abi-${LLVM_MAJOR}-dev libunwind-${LLVM_MAJOR}-dev \
 && rm -rf /var/lib/apt/lists/*

RUN set -eu; \
    case "${TARGETARCH}" in \
      arm64) arch=aarch64; sum="${CMAKE_SHA256_AARCH64}" ;; \
      amd64) arch=x86_64; sum="${CMAKE_SHA256_X86_64}" ;; \
      *) echo "unsupported TARGETARCH ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    file="cmake-${CMAKE_VERSION}-linux-${arch}.tar.gz"; \
    curl -fsSL -o "/tmp/${file}" "https://github.com/Kitware/CMake/releases/download/v${CMAKE_VERSION}/${file}"; \
    echo "${sum}  /tmp/${file}" | sha256sum -c -; \
    mkdir -p /opt/cmake; \
    tar -xzf "/tmp/${file}" -C /opt/cmake --strip-components=1; \
    rm "/tmp/${file}"

# centurion's cmake/llvm-toolchain.cmake finds this LLVM through LLVM_ROOT.
ENV LLVM_ROOT=/usr/lib/llvm-${LLVM_MAJOR}
ENV PATH=/usr/lib/llvm-${LLVM_MAJOR}/bin:/opt/cmake/bin:${PATH}
ENV HOME=/tmp
WORKDIR /work
