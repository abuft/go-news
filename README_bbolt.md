**0. Install the bbolt client**
```sh
go install go.etcd.io/bbolt/cmd/bbolt@v1.3.11
export PATH="$PATH:$(go env GOPATH)/bin"   # usually ~/go/bin
bbolt help
```

**1. File metadata           → Page Size: 4096**
```sh
bbolt info articles.db
```

**2. Buckets                 → articles**
```sh
bbolt buckets articles.db
```

**3. All keys (GUIDs)        → 271 keys in your DB**
```sh
bbolt keys articles.db articles
bbolt keys articles.db articles | wc -l
```

**# 4. One entry, pretty-printed (values are already JSON)**
```sh
bbolt get articles.db articles 'http://heise.de/-10216222' | jq .
# → {"ID": "...", "Title": "Fragen und Antworten zur elektronischen Patientenakte", ...}
```

**5. All entries as a JSON array, e.g. just ID/Title/Published**
```sh
bbolt keys articles.db articles \
  | while IFS= read -r k; do bbolt get articles.db articles "$k"; done \
  | jq -s 'map({ID, Title, Published})'
```

**6. Bucket statistics       → 271 key/value pairs, B+tree levels: 3
```sh
bbolt stats articles.db articles
```

**7. Integrity check         → OK**
```sh
bbolt check articles.db
```