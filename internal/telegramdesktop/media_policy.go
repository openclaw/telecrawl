package telegramdesktop

import (
	"time"

	querymessages "github.com/gotd/td/telegram/query/messages"
	"github.com/gotd/td/tg"
	"github.com/openclaw/telecrawl/internal/store"
)

func freezeMediaPolicyClock(opts ImportOptions, now time.Time) ImportOptions {
	if opts.mediaPolicyNow.IsZero() {
		opts.mediaPolicyNow = now
	}
	return opts
}

func mediaPolicyReferenceTime(opts ImportOptions) time.Time {
	if !opts.mediaPolicyNow.IsZero() {
		return opts.mediaPolicyNow
	}
	return time.Now()
}

func remoteMediaExclusionReason(elem querymessages.Elem, opts ImportOptions, now time.Time) string {
	msg, ok := elem.Msg.(*tg.Message)
	if !ok || msg == nil {
		return ""
	}
	if opts.FetchMediaMaxAge > 0 && now.Sub(time.Unix(int64(msg.Date), 0)) > opts.FetchMediaMaxAge {
		return "age"
	}
	if opts.FetchMediaMaxBytes > 0 && telegramMessageMediaSize(msg) > opts.FetchMediaMaxBytes {
		return "size"
	}
	return ""
}

func recordMediaPolicyExclusion(stats *postboxRemoteMediaStats, elem querymessages.Elem, opts ImportOptions) {
	switch remoteMediaExclusionReason(elem, opts, mediaPolicyReferenceTime(opts)) {
	case "age":
		stats.ExcludedAge++
	case "size":
		stats.ExcludedSize++
	}
}

func mediaPolicyReporting(opts ImportOptions, stats postboxRemoteMediaStats) store.MediaPolicyReporting {
	report := store.MediaPolicyReporting{
		Version: 1, CountingUnit: "remote_media_candidate_occurrence", Enabled: opts.FetchMedia,
	}
	if report.Enabled {
		report.RemoteMediaExcludedAge = stats.ExcludedAge
		report.RemoteMediaExcludedSize = stats.ExcludedSize
	}
	return report
}
