package amtrak

import (
	"context"
	"encoding/json"
	"time"

	"headways-server-template/server"
)

const trainsURL = "https://api-v3.amtraker.com/v3/trains"

func (a *Agency) Poll(ctx context.Context, g *server.GTFS, feed *server.Feed) error {
	data, err := get(ctx, trainsURL)
	if err != nil {
		return err
	}
	var trains map[string][]train
	if err := json.Unmarshal(data, &trains); err != nil {
		return err
	}
	now := time.Now()
	vehicles, predictions := process(g, trains, now)
	feed.Set(vehicles, predictions, now)
	return nil
}
