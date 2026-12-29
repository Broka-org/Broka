#!/usr/bin/env bash
# Offline conversion of a local file whose use is permitted by its owner.
set -euo pipefail
umask 077
if [[ $# != 3 || ! -f "$2" || -L "$2" || -e "$3" || -L "$3" ]]; then
  printf '%s\n' 'Usage: bash tools/prepare-media.sh audio|video input-file new-output.m4a|mp4' >&2
  exit 2
fi
source_path="$(realpath -- "$2")"
output_path="$(realpath -m -- "$3")"
args=(-nostdin -n -hide_banner -loglevel error -protocol_whitelist file -i "$source_path" -map_metadata -1 -map_chapters -1 -sn -dn)
case "$1:$output_path" in
  audio:*.m4a) args+=(-map 0:a:0 -vn -c:a aac -b:a 160k) ;;
  video:*.mp4) args+=(-map 0:v:0 -map '0:a:0?' -vf "scale=w='min(1920,iw)':h='min(1080,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2" -c:v libx264 -crf 23 -pix_fmt yuv420p -c:a aac -b:a 128k) ;;
  *) printf '%s\n' 'Use audio with .m4a or video with .mp4.' >&2; exit 2 ;;
esac
ffmpeg "${args[@]}" -movflags +faststart "$output_path"
