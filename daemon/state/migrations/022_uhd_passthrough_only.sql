-- 022_uhd_passthrough_only: the UHD pipeline never transcodes (it moves the
-- MakeMKV rip as-is to keep HDR10/Dolby Vision intact), so "MakeMKV+HandBrake"
-- was dropped from UHD's engine allow-list. Flip any existing UHD profile on
-- that engine to the passthrough "MakeMKV" engine with matching encoding
-- columns, and drop the HandBrake-only options the MakeMKV schema rejects, so
-- the row still passes ValidateProfile on the next editor save.

UPDATE profiles
SET engine         = 'MakeMKV',
    video_codec    = 'copy',
    quality_preset = '',
    preset         = '',
    hdr_pipeline   = 'passthrough',
    step_count     = 6,
    options_json   = json_remove(options_json, '$.quality_rf', '$.encoder_preset')
WHERE disc_type = 'UHD'
  AND engine = 'MakeMKV+HandBrake';
