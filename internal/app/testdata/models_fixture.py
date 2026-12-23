"""Write rows with the models of the original, and print the schema and the rows as SQL.

Run it from a copy of the original's app directory, with its virtualenv, on a database
that `inv migrate-db` made:

    python models_fixture.py > models.sql

and put the header comment of models.sql back.
"""
import sqlite3
import sys
from datetime import datetime, timezone

from app import models
from app import activitypub as ap
from app.database import SessionLocal

actor_obj = {
    "@context": ["https://www.w3.org/ns/activitystreams", "https://w3id.org/security/v1"],
    "id": "https://remote.test/users/zoe",
    "type": "Person",
    "preferredUsername": "zoe",
    "name": "Zoë ✨ <b>",
    "summary": "<p>Hello &amp; welcome</p>",
    "inbox": "https://remote.test/users/zoe/inbox",
    "outbox": "https://remote.test/users/zoe/outbox",
    "endpoints": {"sharedInbox": "https://remote.test/inbox"},
    "icon": {"type": "Image", "mediaType": "image/png", "url": "https://remote.test/zoe.png"},
    "publicKey": {
        "id": "https://remote.test/users/zoe#main-key",
        "owner": "https://remote.test/users/zoe",
        "publicKeyPem": "-----BEGIN PUBLIC KEY-----\nMIIB\n-----END PUBLIC KEY-----\n",
    },
    "attachment": [{"type": "PropertyValue", "name": "Web", "value": "https://zoe.test"}],
    "tag": [],
    "manuallyApprovesFollowers": False,
    "discoverable": None,
    "x-score": 1.0,
    "x-count": 3,
}
note = {
    "@context": "https://www.w3.org/ns/activitystreams",
    "id": "https://remote.test/notes/1",
    "type": "Note",
    "attributedTo": actor_obj["id"],
    "content": "<p>Ça va? 😀</p>",
    "published": "2024-01-02T03:04:05Z",
    "to": [ap.AS_PUBLIC],
    "cc": [],
}
published = datetime(2024, 1, 2, 3, 4, 5, 678901, tzinfo=timezone.utc)

with SessionLocal() as db:
    actor = models.Actor(
        ap_id=actor_obj["id"], ap_actor=actor_obj, ap_type="Person", handle="@zoe@remote.test"
    )
    db.add(actor)
    db.flush()
    db.add(
        models.InboxObject(
            actor_id=actor.id,
            server="remote.test",
            ap_actor_id=actor_obj["id"],
            ap_type="Note",
            ap_id=note["id"],
            ap_context=None,
            ap_published_at=published,
            ap_object=note,
            visibility=ap.VisibilityEnum.PUBLIC,
            conversation=None,
            voted_for_answers=[],
            og_meta=None,
        )
    )
    db.add(
        models.OutboxObject(
            public_id="0123456789abcdef0123456789abcdef",
            slug="hello-world",
            ap_type="Article",
            ap_id="https://baseline.test/o/0123456789abcdef0123456789abcdef",
            ap_object={"type": "Article", "id": "https://baseline.test/o/0123456789abcdef0123456789abcdef", "name": "Hello world"},
            source="Hello *world*",
            revisions=[],
            visibility=ap.VisibilityEnum.UNLISTED,
            og_meta=[{"url": "https://x.test", "title": "X"}],
        )
    )
    db.commit()

src = sqlite3.connect("data/microblogpub.db")
tables = ["actor", "inbox", "outbox"]
out = []
for t in tables:
    (sql,) = src.execute("SELECT sql FROM sqlite_master WHERE type='table' AND name=?", (t,)).fetchone()
    out.append(sql + ";")
for t in tables:
    cols = [r[1] for r in src.execute(f'PRAGMA table_info("{t}")')]
    for row in src.execute(f'SELECT * FROM "{t}" ORDER BY id'):
        vals = []
        for v in row:
            if v is None:
                vals.append("NULL")
            elif isinstance(v, int):
                vals.append(str(v))
            else:
                vals.append("'" + str(v).replace("'", "''") + "'")
        out.append(f'INSERT INTO "{t}" ({", ".join(cols)}) VALUES ({", ".join(vals)});')
sys.stdout.write("\n".join(out) + "\n")
