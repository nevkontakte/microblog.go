# Detect a poll vote by its name

Status: open, for after parity (marker: `BUG(port)` in `ObjectData.IsLocalReply`,
`internal/app/ap_object.go`). Asked by the owner in the review of batch 7
([#75](https://github.com/nevkontakte/microblog.go/pull/75)).

## The defect

ActivityStreams has no type for a vote. A server sends a vote on a poll as a `Note` that
replies to the `Question`, with the chosen answer as its `name` and no `content`.
Mastodon's `VoteSerializer` and this server's `send_vote` (`app/boxes.py`) send this
shape.

The original tests a vote in two ways:

- `_handle_vote_answer` (`app/boxes.py`) counts the vote when the reply is to a `Question`
  of the outbox and the `Note` has a `name`.
- `is_local_reply` (`app/ap_object.py`) hides a reply to a local object from the stream
  when it has no content.

The second test is weaker:

- A reply to a local object with an empty content is hidden from the stream, as if it were
  a vote.
- A vote that has a content shows in the stream as a reply.

## The correction

Use the test of Mastodon (`poll_vote?` in `app/lib/activitypub/activity/create.rb`): a
`Note` is a vote when it replies to a local `Question` and its `name` is one of the
answers of the `Question`. `IsLocalReply` then needs the replied object, so the correction
moves the test to the caller in `boxes.go`, where the object is known.
