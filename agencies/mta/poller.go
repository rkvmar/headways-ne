package mta

import (
	"context"
	"sync"
	"time"

	gtfs "github.com/MobilityData/gtfs-realtime-bindings/golang/gtfs"
	"google.golang.org/protobuf/proto"

	"headways-server-template/server"
)

var feedURLs = []string{
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-ace",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-bdfm",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-g",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-jz",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-l",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-nqrw",
	"https://api-endpoint.mta.info/Dataservice/mtagtfsfeeds/nyct%2Fgtfs-si",
}

func (a *Agency) Poll(ctx context.Context, g *server.GTFS, feed *server.Feed) error {
	type result struct {
		msg *gtfs.FeedMessage
		err error
	}
	results := make([]result, len(feedURLs))
	var wg sync.WaitGroup
	for i, url := range feedURLs {
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			data, err := get(ctx, url)
			if err != nil {
				results[i].err = err
				return
			}
			msg := &gtfs.FeedMessage{}
			if err := proto.Unmarshal(data, msg); err != nil {
				results[i].err = err
				return
			}
			results[i].msg = msg
		}(i, url)
	}
	wg.Wait()

	var msgs []*gtfs.FeedMessage
	var firstErr error
	for _, r := range results {
		if r.msg != nil {
			msgs = append(msgs, r.msg)
		} else if firstErr == nil {
			firstErr = r.err
		}
	}
	if len(msgs) == 0 {
		return firstErr
	}

	now := time.Now()
	vehicles, predictions := process(g, msgs, now)
	feed.Set(vehicles, predictions, now)
	return nil
}
