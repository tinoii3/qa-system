set -euo pipefail
API="${API:-http://localhost:8080}"
EVENT="$(date +%s)"
SERIAL="CT-CONC-$EVENT"
BODY=$(cat <<EOF
{"station_id":"LEAK-01","event_id":"$EVENT","serial_number":"$SERIAL",
 "tested_at":"2026-11-20T09:30:00+07:00","result":"PASS","clip_file":null}
EOF
)
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "POST x2 at the same time: LEAK-01 / $EVENT ($SERIAL)"
for i in 1 2; do
  curl -s -o "$TMP/$i.json" -w "%{http_code}" -X POST "$API/api/test-runs" \
    -H 'Content-Type: application/json' -d "$BODY" > "$TMP/$i.code" &
done
wait

for i in 1 2; do
  id=$(sed -E 's/.*"id":([0-9]+).*/\1/;q' "$TMP/$i.json")
  echo "  request $i -> HTTP $(cat "$TMP/$i.code"), id=$id"
done
echo "runs stored for $SERIAL:"
curl -s "$API/api/test-runs?serial_number=$SERIAL" | grep -o '"event_id":"[^"]*"' | sort | uniq -c
