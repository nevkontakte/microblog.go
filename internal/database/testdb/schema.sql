-- The schema of Alembic revision a209f0333f5a, the head of the original. It is the
-- schema of the tables and indexes that "alembic upgrade head" makes in an empty
-- database, in the order of sqlite_master. See the package doc for how to make it again.
CREATE TABLE alembic_version (
	version_num VARCHAR(32) NOT NULL,
	CONSTRAINT alembic_version_pkc PRIMARY KEY (version_num)
);
CREATE TABLE actor (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	ap_id VARCHAR NOT NULL,
	ap_actor JSON NOT NULL,
	ap_type VARCHAR NOT NULL,
	handle VARCHAR, is_blocked BOOLEAN DEFAULT '0' NOT NULL, is_deleted BOOLEAN DEFAULT '0' NOT NULL, are_announces_hidden_from_stream BOOLEAN DEFAULT '0' NOT NULL,
	PRIMARY KEY (id)
);
CREATE UNIQUE INDEX ix_actor_ap_id ON actor (ap_id);
CREATE INDEX ix_actor_handle ON actor (handle);
CREATE INDEX ix_actor_id ON actor (id);
CREATE TABLE inbox (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	actor_id INTEGER NOT NULL,
	server VARCHAR NOT NULL,
	is_hidden_from_stream BOOLEAN NOT NULL,
	ap_actor_id VARCHAR NOT NULL,
	ap_type VARCHAR NOT NULL,
	ap_id VARCHAR NOT NULL,
	ap_context VARCHAR,
	ap_published_at DATETIME NOT NULL,
	ap_object JSON NOT NULL,
	activity_object_ap_id VARCHAR,
	visibility VARCHAR(14) NOT NULL,
	relates_to_inbox_object_id INTEGER,
	relates_to_outbox_object_id INTEGER,
	undone_by_inbox_object_id INTEGER,
	liked_via_outbox_object_ap_id VARCHAR,
	announced_via_outbox_object_ap_id VARCHAR,
	voted_for_answers JSON,
	is_bookmarked BOOLEAN NOT NULL,
	is_deleted BOOLEAN NOT NULL,
	is_transient BOOLEAN DEFAULT '0' NOT NULL,
	replies_count INTEGER NOT NULL,
	og_meta JSON, conversation VARCHAR, has_local_mention BOOLEAN DEFAULT '0' NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(actor_id) REFERENCES actor (id),
	FOREIGN KEY(relates_to_inbox_object_id) REFERENCES inbox (id),
	FOREIGN KEY(relates_to_outbox_object_id) REFERENCES outbox (id),
	FOREIGN KEY(undone_by_inbox_object_id) REFERENCES inbox (id)
);
CREATE INDEX ix_inbox_activity_object_ap_id ON inbox (activity_object_ap_id);
CREATE UNIQUE INDEX ix_inbox_ap_id ON inbox (ap_id);
CREATE INDEX ix_inbox_ap_type ON inbox (ap_type);
CREATE INDEX ix_inbox_id ON inbox (id);
CREATE TABLE incoming_activity (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	webmention_source VARCHAR,
	sent_by_ap_actor_id VARCHAR,
	ap_id VARCHAR,
	ap_object JSON,
	tries INTEGER NOT NULL,
	next_try DATETIME,
	last_try DATETIME,
	is_processed BOOLEAN NOT NULL,
	is_errored BOOLEAN NOT NULL,
	error VARCHAR,
	PRIMARY KEY (id)
);
CREATE INDEX ix_incoming_activity_ap_id ON incoming_activity (ap_id);
CREATE INDEX ix_incoming_activity_id ON incoming_activity (id);
CREATE TABLE indieauth_authorization_request (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	code VARCHAR NOT NULL,
	scope VARCHAR NOT NULL,
	redirect_uri VARCHAR NOT NULL,
	client_id VARCHAR NOT NULL,
	code_challenge VARCHAR,
	code_challenge_method VARCHAR,
	is_used BOOLEAN NOT NULL,
	PRIMARY KEY (id)
);
CREATE UNIQUE INDEX ix_indieauth_authorization_request_code ON indieauth_authorization_request (code);
CREATE INDEX ix_indieauth_authorization_request_id ON indieauth_authorization_request (id);
CREATE TABLE outbox (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	is_hidden_from_homepage BOOLEAN NOT NULL,
	public_id VARCHAR NOT NULL,
	ap_type VARCHAR NOT NULL,
	ap_id VARCHAR NOT NULL,
	ap_context VARCHAR,
	ap_object JSON NOT NULL,
	activity_object_ap_id VARCHAR,
	source VARCHAR,
	revisions JSON,
	ap_published_at DATETIME NOT NULL,
	visibility VARCHAR(14) NOT NULL,
	likes_count INTEGER NOT NULL,
	announces_count INTEGER NOT NULL,
	replies_count INTEGER NOT NULL,
	webmentions_count INTEGER DEFAULT '0' NOT NULL,
	og_meta JSON,
	is_pinned BOOLEAN NOT NULL,
	is_transient BOOLEAN DEFAULT '0' NOT NULL,
	is_deleted BOOLEAN NOT NULL,
	relates_to_inbox_object_id INTEGER,
	relates_to_outbox_object_id INTEGER,
	relates_to_actor_id INTEGER,
	undone_by_outbox_object_id INTEGER, conversation VARCHAR, slug VARCHAR,
	PRIMARY KEY (id),
	FOREIGN KEY(relates_to_actor_id) REFERENCES actor (id),
	FOREIGN KEY(relates_to_inbox_object_id) REFERENCES inbox (id),
	FOREIGN KEY(relates_to_outbox_object_id) REFERENCES outbox (id),
	FOREIGN KEY(undone_by_outbox_object_id) REFERENCES outbox (id)
);
CREATE INDEX ix_outbox_activity_object_ap_id ON outbox (activity_object_ap_id);
CREATE UNIQUE INDEX ix_outbox_ap_id ON outbox (ap_id);
CREATE INDEX ix_outbox_ap_type ON outbox (ap_type);
CREATE INDEX ix_outbox_id ON outbox (id);
CREATE INDEX ix_outbox_public_id ON outbox (public_id);
CREATE TABLE upload (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	content_type VARCHAR NOT NULL,
	content_hash VARCHAR NOT NULL,
	has_thumbnail BOOLEAN NOT NULL,
	blurhash VARCHAR,
	width INTEGER,
	height INTEGER,
	PRIMARY KEY (id),
	UNIQUE (content_hash)
);
CREATE INDEX ix_upload_id ON upload (id);
CREATE TABLE follower (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	actor_id INTEGER NOT NULL,
	inbox_object_id INTEGER NOT NULL,
	ap_actor_id VARCHAR NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(actor_id) REFERENCES actor (id),
	FOREIGN KEY(inbox_object_id) REFERENCES inbox (id),
	UNIQUE (actor_id),
	UNIQUE (ap_actor_id)
);
CREATE INDEX ix_follower_id ON follower (id);
CREATE TABLE following (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	actor_id INTEGER NOT NULL,
	outbox_object_id INTEGER NOT NULL,
	ap_actor_id VARCHAR NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(actor_id) REFERENCES actor (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id),
	UNIQUE (actor_id),
	UNIQUE (ap_actor_id)
);
CREATE INDEX ix_following_id ON following (id);
CREATE TABLE indieauth_access_token (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	indieauth_authorization_request_id INTEGER,
	access_token VARCHAR NOT NULL,
	expires_in INTEGER NOT NULL,
	scope VARCHAR NOT NULL,
	is_revoked BOOLEAN NOT NULL, refresh_token VARCHAR, was_refreshed BOOLEAN DEFAULT '0' NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(indieauth_authorization_request_id) REFERENCES indieauth_authorization_request (id)
);
CREATE UNIQUE INDEX ix_indieauth_access_token_access_token ON indieauth_access_token (access_token);
CREATE INDEX ix_indieauth_access_token_id ON indieauth_access_token (id);
CREATE TABLE outbox_object_attachment (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	filename VARCHAR NOT NULL,
	alt VARCHAR,
	outbox_object_id INTEGER NOT NULL,
	upload_id INTEGER NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id),
	FOREIGN KEY(upload_id) REFERENCES upload (id)
);
CREATE INDEX ix_outbox_object_attachment_id ON outbox_object_attachment (id);
CREATE TABLE outgoing_activity (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	recipient VARCHAR NOT NULL,
	outbox_object_id INTEGER,
	inbox_object_id INTEGER,
	webmention_target VARCHAR,
	tries INTEGER NOT NULL,
	next_try DATETIME,
	last_try DATETIME,
	last_status_code INTEGER,
	last_response VARCHAR,
	is_sent BOOLEAN NOT NULL,
	is_errored BOOLEAN NOT NULL,
	error VARCHAR,
	PRIMARY KEY (id),
	FOREIGN KEY(inbox_object_id) REFERENCES inbox (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id)
);
CREATE INDEX ix_outgoing_activity_id ON outgoing_activity (id);
CREATE TABLE poll_answer (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	outbox_object_id INTEGER NOT NULL,
	poll_type VARCHAR NOT NULL,
	inbox_object_id INTEGER NOT NULL,
	actor_id INTEGER NOT NULL,
	name VARCHAR NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(actor_id) REFERENCES actor (id),
	FOREIGN KEY(inbox_object_id) REFERENCES inbox (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id),
	CONSTRAINT uix_outbox_object_id_name_actor_id UNIQUE (outbox_object_id, name, actor_id)
);
CREATE INDEX ix_poll_answer_id ON poll_answer (id);
CREATE UNIQUE INDEX uix_one_of_outbox_object_id_actor_id ON poll_answer (outbox_object_id, actor_id) WHERE poll_type = "oneOf";
CREATE TABLE tagged_outbox_object (
	id INTEGER NOT NULL,
	outbox_object_id INTEGER NOT NULL,
	tag VARCHAR NOT NULL,
	PRIMARY KEY (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id),
	CONSTRAINT uix_tagged_object UNIQUE (outbox_object_id, tag)
);
CREATE INDEX ix_tagged_outbox_object_id ON tagged_outbox_object (id);
CREATE INDEX ix_tagged_outbox_object_tag ON tagged_outbox_object (tag);
CREATE TABLE webmention (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	is_deleted BOOLEAN NOT NULL,
	source VARCHAR NOT NULL,
	source_microformats JSON,
	target VARCHAR NOT NULL,
	outbox_object_id INTEGER NOT NULL, webmention_type VARCHAR(7),
	PRIMARY KEY (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id),
	CONSTRAINT uix_source_target UNIQUE (source, target)
);
CREATE INDEX ix_webmention_id ON webmention (id);
CREATE UNIQUE INDEX ix_webmention_source ON webmention (source);
CREATE INDEX ix_webmention_target ON webmention (target);
CREATE TABLE notifications (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	notification_type VARCHAR(23),
	is_new BOOLEAN NOT NULL,
	actor_id INTEGER,
	outbox_object_id INTEGER,
	inbox_object_id INTEGER,
	webmention_id INTEGER, is_accepted BOOLEAN, is_rejected BOOLEAN,
	PRIMARY KEY (id),
	FOREIGN KEY(actor_id) REFERENCES actor (id),
	FOREIGN KEY(inbox_object_id) REFERENCES inbox (id),
	FOREIGN KEY(outbox_object_id) REFERENCES outbox (id),
	CONSTRAINT fk_webmention_id FOREIGN KEY(webmention_id) REFERENCES webmention (id)
);
CREATE INDEX ix_notifications_id ON notifications (id);
CREATE INDEX ix_outbox_slug ON outbox (slug);
CREATE TABLE oauth_client (
	id INTEGER NOT NULL,
	created_at DATETIME NOT NULL,
	client_name VARCHAR NOT NULL,
	redirect_uris JSON,
	client_uri VARCHAR,
	logo_uri VARCHAR,
	scope VARCHAR,
	client_id VARCHAR NOT NULL,
	client_secret VARCHAR NOT NULL,
	PRIMARY KEY (id),
	UNIQUE (client_secret)
);
CREATE UNIQUE INDEX ix_oauth_client_client_id ON oauth_client (client_id);
CREATE INDEX ix_oauth_client_id ON oauth_client (id);
CREATE UNIQUE INDEX ix_indieauth_access_token_refresh_token ON indieauth_access_token (refresh_token);
INSERT INTO alembic_version (version_num) VALUES ('a209f0333f5a');
