-- AI headline and tag jobs used to give up for good when the model answered
-- with a headline that was too long. Give every one that gave up another try.
UPDATE jobs SET status = 'pending', attempts = 0, last_error = NULL,
    run_after = strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')
WHERE kind = 'enrich_story' AND status = 'failed';
