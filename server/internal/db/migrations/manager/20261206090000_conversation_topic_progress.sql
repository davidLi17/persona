CREATE TABLE assistant_conversation_topic_progress (
    logical_conversation_id text NOT NULL,
    topic_id text NOT NULL,
    board_version bigint NOT NULL,
    history text NOT NULL,
    epoch bigint NOT NULL,
    projection_version bigint NOT NULL,
    latest_fingerprint text NOT NULL,
    last_briefed_fingerprint text NOT NULL,
    payload jsonb NOT NULL,
    reopened_at timestamptz,
    last_briefed_at timestamptz,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (logical_conversation_id, topic_id)
);

CREATE INDEX assistant_conversation_topic_progress_updated
    ON assistant_conversation_topic_progress(updated_at, logical_conversation_id, topic_id);
