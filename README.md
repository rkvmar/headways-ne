# Headways Server Template

This is a minimal Go server that implements the Headways API for public transit agencies. As an example, it supports NYC Subway (MTA) and Boston's MBTA. You can use this template to build a Headways compatible server for any city or agency.

## How to Add a New Agency

To create a server for your own city or agency, follow these steps:

1. **Create a new agency package:**

   - Make a new directory under `agencies/`, e.g. `agencies/yourcity/`.
   - Implement the `server.Agency` interface in a new Go file (e.g. `yourcity.go`). You’ll need to provide:
     - `ID`, `Name`, `ShortName`
     - `PollInterval`
     - `LoadStatic(dir string) (*server.GTFS, error)`
     - `Poll(feed *server.Feed, gtfs *server.GTFS) error`

   - Use the MTA or MBTA implementations as references (`agencies/mta/`, `agencies/mbta/`).

2. **Register your agency:**

   - In `agencies/register.go`, add a blank import for your new package:
     ```go
     import _ "headways-server-template/agencies/yourcity"
     ```
   - In your agency package’s `init()` function, call:
     ```go
     server.Register(New())
     ```

3. **Configure agency metadata:**

   - Edit `agencies.json` to add your agency’s name, timezone (IANA format, e.g. `America/Chicago`), and route colors.

4. **Test your server:**

   - Run `go run .` and check that your agency appears in the Headways client.
   - Make sure your GTFS and realtime feeds are being loaded and polled correctly.

## Project Structure

```
main.go                 starts the HTTP server
server.json             API version, features, and default map view
agencies.json           agency names, timezones, and route colors
server/                 core plumbing (no need to modify)
  app.go                Agency interface, registry, and HTTP routes
  gtfs.go               static GTFS parser and stop groups
  feed.go               live feed store and stop boards
  graphql.go            the GraphQL schema
agencies/
  register.go           register agencies here
  mta/                  MTA implementation (reference)
  mbta/                 MBTA implementation (reference)
  yourcity/             your new agency implementation
```

## server.json

The `server.json` file describes your server to the Headways client. It controls:

- **apiVersion**: The API version your server implements.
- **name**: The display name for your server.
- **features**: Which Headways features your server supports (e.g., `vehicles`, `trips`, `stops`, `predictions`). The client will only show screens for features listed here.
- **defaultView**: The default map center and zoom when users open the client (latitude, longitude, zoom).

Example:
```json
{
  "apiVersion": "v1",
  "name": "Headways Server Template",
  "features": ["vehicles", "trips", "stops", "predictions"],
  "defaultView": { "lat": 40.7527, "lng": -73.9772, "zoom": 11 }
}
```

You can edit this file to change your server’s name, enable or disable features, or set the default map view for your city.

## API Overview

- `POST /api` — GraphQL endpoint (`agencies`, `routes`, `stops`, `stopGroups`, `stop`, `vehicleFeed`, `tripDetail`, `tripPredictions`, `shape`)
- `GET /server.json` — Server features and map defaults
- `GET /agencies.json` — Agencies, timezones, and colors

## Tips

- Use the MTA and MBTA agency code as a starting point for your own.
  - MBTA is an example of an agency that provides locations
  - MTA is an example of an agency that does not, so there is logic to estimate locations based on times
- `LoadStatic` should parse your agency’s GTFS data using `server.LoadGTFS(dir)`.
- `Poll` should fetch and process your agency’s realtime data, populating the `server.Feed`.
