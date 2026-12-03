#!/bin/sh
# Upload an image clip to S3-compatible storage (R2, S3, ...); prints its public URL.
#
# For an image action with output = "copy": the link replaces the clip.
# Settings come from the environment, usually the [env] table in
# actions.toml:
#
#   CLIPTUI_S3_ENDPOINT    S3 API endpoint, e.g. https://<account>.r2.cloudflarestorage.com
#   CLIPTUI_S3_BUCKET      bucket name
#   CLIPTUI_S3_PUBLIC_URL  public base URL the bucket is served at (no trailing /)
#   CLIPTUI_S3_PREFIX      optional key prefix, e.g. "shots/"
#   CLIPTUI_S3_CACHE_CONTROL  Cache-Control stored on the object; default
#                          "public, max-age=31536000, immutable" (names
#                          are unique, so a CDN in front, e.g. Cloudflare
#                          on an R2 custom domain, can keep them a year)
#   CLIPTUI_S3_COMPRESS    "pngquant" (default): shrink PNGs before upload,
#                          typically ~75% for screenshots; it keeps the
#                          original if quality would drop below 70 or the
#                          result isn't smaller. "off" uploads as is.
#   CLIPTUI_S3_OP_ITEM     1Password item, op://vault/item, with fields
#                          "access key id" and "secret access key"; read on
#                          each upload. Or set AWS_ACCESS_KEY_ID and
#                          AWS_SECRET_ACCESS_KEY yourself instead.
#
# Keys reach s5cmd through the environment only, never argv or disk.
# Object names are date-time plus 16 random hex characters, so links
# sort by date but can't be guessed.
# Needs: s5cmd, openssl; op when CLIPTUI_S3_OP_ITEM is used; pngquant
# for compression (skipped if missing).
export PATH="/opt/homebrew/bin:/usr/local/bin:$HOME/.local/bin:$PATH"

fail() {
	echo "$*" >&2
	exit 1
}

file=${CLIPTUI_FILE:-$1}
[ -n "$file" ] && [ -f "$file" ] || fail "no image file (image clips only)"
for v in CLIPTUI_S3_ENDPOINT CLIPTUI_S3_BUCKET CLIPTUI_S3_PUBLIC_URL; do
	eval "[ -n \"\$$v\" ]" || fail "$v not set (see [env] in actions.toml)"
done

if [ -z "$AWS_ACCESS_KEY_ID" ] || [ -z "$AWS_SECRET_ACCESS_KEY" ]; then
	[ -n "$CLIPTUI_S3_OP_ITEM" ] || fail "no S3 keys: set CLIPTUI_S3_OP_ITEM"
	AWS_ACCESS_KEY_ID=$(op read "$CLIPTUI_S3_OP_ITEM/access key id") &&
		AWS_SECRET_ACCESS_KEY=$(op read "$CLIPTUI_S3_OP_ITEM/secret access key") ||
		fail "1Password: can't read $CLIPTUI_S3_OP_ITEM"
fi
export AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY
export AWS_REGION="${AWS_REGION:-auto}"

ext=${file##*.}
case $ext in
png) type=image/png ;;
jpg | jpeg) type=image/jpeg ;;
gif) type=image/gif ;;
webp) type=image/webp ;;
*) ext=png type=image/png ;;
esac
key="${CLIPTUI_S3_PREFIX}$(date +%Y%m%d-%H%M%S)-$(openssl rand -hex 8).$ext"

# Lossy palette PNG: screenshots look the same at a quarter of the size.
# Exit 98/99 (would be larger / below the quality floor) keeps the original.
if [ "$ext" = png ] && [ "${CLIPTUI_S3_COMPRESS:-pngquant}" = pngquant ] &&
	command -v pngquant >/dev/null 2>&1; then
	tmp=$(mktemp -t cliptui-upload) || fail "mktemp failed"
	trap 'rm -f "$tmp"' EXIT
	if pngquant --quality=70-95 --speed 3 --strip --skip-if-larger --force \
		--output "$tmp" -- "$file" 2>/dev/null && [ -s "$tmp" ]; then
		file=$tmp
	fi
fi

cache=${CLIPTUI_S3_CACHE_CONTROL:-public, max-age=31536000, immutable}
s5cmd --endpoint-url "$CLIPTUI_S3_ENDPOINT" cp --content-type "$type" --cache-control "$cache" \
	"$file" "s3://$CLIPTUI_S3_BUCKET/$key" >/dev/null 2>&1 ||
	fail "upload failed"

if command -v toast >/dev/null 2>&1; then
	toast -d 1.5 "🔗  Link copied" >/dev/null 2>&1 &
fi
printf '%s/%s' "${CLIPTUI_S3_PUBLIC_URL%/}" "$key"
