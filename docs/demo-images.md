# Sightline demo images

The dashboard screenshots in [the product gallery](../application/app/public/marketing/product/) show sample records. The camera scenes are fictional. They were generated with the built-in image generation tool and exported as JPEGs for the website and presentation. The example labels and scores illustrate the interface and do not measure detector accuracy.

## Run the dashboard demo

The README shows the built SolidJS application in Chrome with the Go relay and a temporary SQLite workspace. The [demo program](verification/demo/main.go) uses the relay's stores to insert two cameras, two agents, four events and four sightings of the fictional Operator 14. It saves copies of the two scene images through the snapshot manager. All detections, times, confidence values and links between sightings are examples. No model or camera is involved.

Use a clean checkout, Go 1.24 with a C compiler, Bash and Bun. Start at the repository root. Build in a disposable checkout if you need to preserve existing frontend output or a local lockfile.

```bash
(
  set -e
  cd application/app
  bun install
  VITE_RELAY_API_URL=http://127.0.0.1:18702 VITE_POSTHOG_KEY='' VITE_MARKETING_HOST='' bun run build
  cd ../relay
  read -r -s -p 'Choose a temporary password (12 to 72 bytes) ' SIGHTLINE_DEMO_PASSWORD
  echo
  export SIGHTLINE_DEMO_PASSWORD
  CGO_ENABLED=1 go run ../../docs/verification/demo/main.go
)
```

1. Open [the local demo](http://127.0.0.1:18702/) in a private browser window and sign in with `demo@example.invalid` and the temporary password. Never reuse an existing password.
2. In [Investigate](assets/events.png), find the hard-hat event. In [Timeline](assets/timeline.png), select the sample identity and choose **Reveal audited evidence**. Records span the last nine minutes. Include yesterday if you start just after midnight.
3. Compare [Performance](assets/analysis.png) with the four seeded records. Open **Control → Agents** to see the [pipeline controls](assets/control.png). Live feeds and inference processes are outside this preview.

The demo serves only the dashboard API on loopback. It uses fresh signing secrets, stops after 15 minutes or Ctrl+C, and removes its temporary workspace on normal exit. Close the private window to discard the browser session. A forced kill can leave temporary files. Do not use this program with real recordings.

The full views were captured at desktop widths of 1,300–1,780 pixels. On narrow README screens, the opening image shows [one event card](assets/alert.png) captured directly from the same app at a 740-pixel viewport. This is a component detail. Use a desktop browser for the workspace, as the expanded sidebar crowds the event area at phone width. Open an image at native size to inspect labels. The camera scenes below were created separately from the dashboard.

## [Warehouse aisle](../application/app/public/marketing/shots/warehouse-aisle.jpg)

The detection example positions two overlays relative to this image in [DetectionDemo.tsx](../application/app/src/components/marketing/home/DetectionDemo.tsx). If you change the image, check both boxes at desktop and mobile widths.

### Generation prompt

> A photorealistic, unbranded frame from a fixed security camera mounted high on the wall in a tidy industrial warehouse. Landscape 16:9 view looking diagonally down at a broad concrete aisle between shelves of plain brown cartons in blue and orange racks, with yellow lane markings. Exactly two unrelated fictional adult workers are walking away from the camera, fully visible head to toe, clearly separated around the left and right thirds of the frame in the middle distance. The worker on the left wears a fluorescent lime safety vest over a dark shirt, with short dark hair and a bare head. The worker on the right wears a white hard hat, dark blue coveralls and no reflective vest. Both are seen from behind with no visible faces. Bright neutral industrial lighting, realistic scale, mildly wide angle, crisp details. The photo fills the entire image. No readable text, numbers, logos, watermarks, graphics, timestamp, borders, boxes or annotations.

## [Receiving bay](../application/app/public/marketing/shots/receiving-bay.jpg)

### Generation prompt

> A realistic unbranded 16:9 landscape security camera still of a goods receiving bay, from a fixed high corner looking down diagonally. One fictional adult warehouse operator seen from behind near the center wearing an orange high visibility vest and a white hard hat scanning an unmarked box on a waist-high packing table. Neatly stacked wooden pallets of plain brown shipping boxes, a closed gray rolling door, yellow floor lines, blue industrial shelving. Clear, evenly lit interior with a little natural light. Documentary camera feed with clean detail and no posing. No visible faces, no words, logos, text, graphics, numbers, timestamps, borders, watermarks, UI or annotation.
