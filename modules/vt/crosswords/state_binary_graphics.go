// Binary state snapshot graphics and in-flight kitty chunk encoding.

package crosswords

import (
	"slices"
	"sort"
	"time"

	"github.com/antgroup/hugescm/modules/graphics"
)

// pendingStashBytes is the total in-flight chunked-transfer payload size.
func (t *Crosswords) pendingStashBytes() int {
	total := 0
	for _, tr := range t.kittyChunked {
		total += len(tr.cmd.payload)
	}
	return total
}

// putKittyChunked writes in-flight m=1 transmissions and the current chunk pin.
func putKittyChunked(w *stateWriter, t *Crosswords) {
	putTableCount(w, len(t.kittyChunked))
	keys := make([]uint32, 0, len(t.kittyChunked))
	for key := range t.kittyChunked {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		w.putUvarint(uint64(key))
		putKittyCommand(w, &t.kittyChunked[key].cmd)
	}
	w.putUvarint(uint64(t.kittyCurrentChunkKey))
}

func putKittyCommand(w *stateWriter, cmd *kittyCommand) {
	w.putUvarint(uint64(cmd.action))
	w.putUvarint(uint64(cmd.quiet))
	w.putBool(cmd.implicitID)
	w.putUvarint(uint64(cmd.format))
	w.putUvarint(uint64(cmd.medium))
	w.putUvarint(uint64(cmd.compression))
	w.putUvarint(uint64(cmd.width))
	w.putUvarint(uint64(cmd.height))
	w.putUvarint(uint64(cmd.size))
	w.putUvarint(uint64(cmd.offset))
	w.putUvarint(uint64(cmd.imageID))
	w.putUvarint(uint64(cmd.imageNumber))
	w.putUvarint(uint64(cmd.placementID))
	w.putBool(cmd.more)
	w.putUvarint(uint64(cmd.sourceX))
	w.putUvarint(uint64(cmd.sourceY))
	w.putUvarint(uint64(cmd.sourceWidth))
	w.putUvarint(uint64(cmd.sourceHeight))
	w.putUvarint(uint64(cmd.cellXOffset))
	w.putUvarint(uint64(cmd.cellYOffset))
	w.putUvarint(uint64(cmd.columns))
	w.putUvarint(uint64(cmd.rows))
	w.putUvarint(uint64(cmd.cursorMove))
	w.putBool(cmd.virtualPlace)
	w.putVarint(int64(cmd.zIndex))
	w.putUvarint(uint64(cmd.frameNumber))
	w.putUvarint(uint64(cmd.editFrame))
	w.putVarint(int64(cmd.frameGapMS))
	w.putUvarint(uint64(cmd.compMode))
	w.putUvarint(uint64(cmd.compBG))
	w.putUvarint(uint64(cmd.animAction))
	w.putUvarint(uint64(cmd.animLoops))
	w.putBool(cmd.chunkOnly)
	w.putString(cmd.parseError)
	w.putUvarint(uint64(cmd.deletePolicy))
	w.putBool(cmd.deleteFreed)
	w.putBytes(cmd.payload)
}

// putTableCount writes a table length, refusing counts the decoder would reject.
func putTableCount(w *stateWriter, n int) {
	if n > stateMaxTable {
		w.fail()
		return
	}
	w.putUvarint(uint64(n))
}

// getKittyChunked reads in-flight m=1 transmissions and the current chunk pin.
func getKittyChunked(r *stateReader) (map[uint32]*kittyChunkedTransmission, uint32) {
	count := int(r.uvarint())
	if r.err || count < 0 || count > stateMaxTable {
		r.fail()
		return nil, 0
	}
	var chunked map[uint32]*kittyChunkedTransmission
	if count > 0 {
		chunked = make(map[uint32]*kittyChunkedTransmission, count)
	}
	budget := stateMaxGraphicBytes
	for range count {
		key := r.uint32Val()
		cmd := getKittyCommand(r, &budget)
		if r.err {
			return nil, 0
		}
		chunked[key] = &kittyChunkedTransmission{cmd: cmd, lastTouched: time.Now()}
	}
	chunkKey := r.uint32Val()
	if r.err {
		return nil, 0
	}
	return chunked, chunkKey
}

func getKittyCommand(r *stateReader, budget *int) kittyCommand {
	var cmd kittyCommand
	action := r.uvarint()
	if action > uint64(kittyCompose) {
		r.fail()
		return cmd
	}
	cmd.action = kittyAction(action)
	cmd.quiet = r.uint8Val()
	if cmd.quiet > 2 {
		r.fail()
		return cmd
	}
	cmd.implicitID = r.boolVal()
	format := r.uvarint()
	if format > uint64(kittyPNG) {
		r.fail()
		return cmd
	}
	cmd.format = kittyFormat(format)
	medium := r.uvarint()
	if medium > uint64(kittySharedMemory) {
		r.fail()
		return cmd
	}
	cmd.medium = kittyMedium(medium)
	compression := r.uvarint()
	if compression > uint64(kittyZlib) {
		r.fail()
		return cmd
	}
	cmd.compression = kittyCompression(compression)
	cmd.width = r.uint32Val()
	cmd.height = r.uint32Val()
	cmd.size = r.uint32Val()
	cmd.offset = r.uint32Val()
	cmd.imageID = r.uint32Val()
	cmd.imageNumber = r.uint32Val()
	cmd.placementID = r.uint32Val()
	cmd.more = r.boolVal()
	cmd.sourceX = r.uint32Val()
	cmd.sourceY = r.uint32Val()
	cmd.sourceWidth = r.uint32Val()
	cmd.sourceHeight = r.uint32Val()
	cmd.cellXOffset = r.uint32Val()
	cmd.cellYOffset = r.uint32Val()
	cmd.columns = r.uint32Val()
	cmd.rows = r.uint32Val()
	cmd.cursorMove = r.uint8Val()
	if cmd.cursorMove > 1 {
		r.fail()
		return cmd
	}
	cmd.virtualPlace = r.boolVal()
	cmd.zIndex = int32(r.varint())
	cmd.frameNumber = r.uint32Val()
	cmd.editFrame = r.uint32Val()
	cmd.frameGapMS = int32(r.varint())
	cmd.compMode = r.uint8Val()
	if cmd.compMode > 1 {
		r.fail()
		return cmd
	}
	cmd.compBG = r.uint32Val()
	cmd.animAction = r.uint8Val()
	if cmd.animAction > 3 {
		r.fail()
		return cmd
	}
	cmd.animLoops = r.uint32Val()
	cmd.chunkOnly = r.boolVal()
	cmd.parseError = r.string()
	policy := r.uvarint()
	if policy > uint64(kittyDelGeometry) {
		r.fail()
		return cmd
	}
	cmd.deletePolicy = kittyDeletePolicy(policy)
	cmd.deleteFreed = r.boolVal()
	if *budget < 0 {
		r.fail()
		return cmd
	}
	payload := r.bytes(*budget)
	if r.err || len(payload) > *budget {
		r.fail()
		return cmd
	}
	*budget -= len(payload)
	cmd.payload = append([]byte(nil), payload...)
	return cmd
}

// hasOversizedGraphicsStash reports a pending chunked-graphics stash above the encoding budget.
func (t *Crosswords) hasOversizedGraphicsStash() bool {
	return t.pendingStashBytes() > stateMaxGraphicBytes
}

// stateMaxGraphicBytes caps the decoded graphics pool for one snapshot; variable so tests can shrink it.
var stateMaxGraphicBytes = 256 << 20

// putBudgetBytes writes a graphics payload charged against budget.
func putBudgetBytes(w *stateWriter, data []byte, budget *int) {
	if len(data) > *budget {
		w.fail()
		return
	}
	*budget -= len(data)
	w.putBytes(data)
}

// putGraphicData writes one image payload; display dimensions are derived after restore.
func putGraphicData(w *stateWriter, gd graphics.GraphicData, budget *int) {
	w.putUvarint(uint64(gd.ID))
	w.putUvarint(uint64(gd.Width))
	w.putUvarint(uint64(gd.Height))
	w.putByte(byte(gd.ColorType))
	putBudgetBytes(w, gd.Pixels, budget)
	w.putBool(gd.IsOpaque)
	if gd.Resize == nil {
		w.putByte(0)
		return
	}
	w.putByte(1)
	w.putByte(byte(gd.Resize.Width.Kind))
	w.putUvarint(uint64(gd.Resize.Width.N))
	w.putByte(byte(gd.Resize.Height.Kind))
	w.putUvarint(uint64(gd.Resize.Height.N))
	w.putBool(gd.Resize.PreserveAspectRatio)
}

func getGraphicData(r *stateReader, budget *int) (graphics.GraphicData, error) {
	var gd graphics.GraphicData
	gd.ID = graphics.NewGraphicID(r.uvarint())
	gd.Width = int(r.uvarint())
	gd.Height = int(r.uvarint())
	gd.ColorType = graphics.ColorType(r.byteVal())
	if gd.Width < 0 || gd.Height < 0 ||
		gd.Width > graphics.MaxGraphicDimension || gd.Height > graphics.MaxGraphicDimension ||
		(gd.ColorType != graphics.ColorTypeRGB && gd.ColorType != graphics.ColorTypeRGBA) {
		return gd, r.bad()
	}
	n := gd.Width * gd.Height * gd.ColorType.BytesPerPixel()
	if n > *budget {
		return gd, r.bad()
	}
	gd.Pixels = append([]byte(nil), r.bytes(n)...)
	if r.err || len(gd.Pixels) != n {
		return gd, r.bad()
	}
	*budget -= n
	gd.IsOpaque = r.boolVal()
	if r.byteVal() != 0 {
		widthKind := graphics.ResizeKind(r.byteVal())
		widthN := r.uint32Val()
		heightKind := graphics.ResizeKind(r.byteVal())
		heightN := r.uint32Val()
		if widthKind < graphics.ResizeAuto || widthKind > graphics.ResizeWindowPercent ||
			heightKind < graphics.ResizeAuto || heightKind > graphics.ResizeWindowPercent {
			return gd, r.bad()
		}
		gd.Resize = &graphics.ResizeCommand{
			Width:               graphics.ResizeParameter{Kind: widthKind, N: widthN},
			Height:              graphics.ResizeParameter{Kind: heightKind, N: heightN},
			PreserveAspectRatio: r.boolVal(),
		}
	}
	if r.err {
		return gd, r.bad()
	}
	return gd, nil
}

// putGraphicsScreen writes one screen's placements, kitty store, numbers, virtual placements, animations, and anonymous markers.
func putGraphicsScreen(w *stateWriter, g *graphicsScreen, budget *int) {
	putTableCount(w, len(g.graphics))
	for _, p := range g.graphics {
		w.putVarint(int64(p.AnchorCol))
		w.putVarint(int64(p.AnchorRow))
		w.putUvarint(p.ID.Get())
		w.putByte(p.MoveAfter)
		w.putUvarint(uint64(p.CellXOffset))
		w.putUvarint(uint64(p.CellYOffset))
		w.putVarint(int64(p.ZIndex))
		w.putByte(byte(p.Layer))
		putGraphicData(w, p.Data, budget)
	}

	ids := make([]uint32, 0, len(g.kittyImages))
	for id := range g.kittyImages {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	putTableCount(w, len(ids))
	for _, id := range ids {
		w.putUvarint(uint64(id))
		putGraphicData(w, g.kittyImages[id], budget)
	}

	numbers := make([]uint32, 0, len(g.kittyImageNumbers))
	for number := range g.kittyImageNumbers {
		numbers = append(numbers, number)
	}
	slices.Sort(numbers)
	putTableCount(w, len(numbers))
	for _, number := range numbers {
		w.putUvarint(uint64(number))
		w.putUvarint(uint64(g.kittyImageNumbers[number]))
	}

	keys := make([]kittyVPKey, 0, len(g.kittyVirtualPlacements))
	for key := range g.kittyVirtualPlacements {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].imageID != keys[j].imageID {
			return keys[i].imageID < keys[j].imageID
		}
		return keys[i].placementID < keys[j].placementID
	})
	putTableCount(w, len(keys))
	for _, key := range keys {
		p := g.kittyVirtualPlacements[key]
		w.putUvarint(uint64(p.imageID))
		w.putUvarint(uint64(p.placementID))
		w.putUvarint(uint64(p.columns))
		w.putUvarint(uint64(p.rows))
		w.putUvarint(uint64(p.sourceX))
		w.putUvarint(uint64(p.sourceY))
		w.putUvarint(uint64(p.sourceWidth))
		w.putUvarint(uint64(p.sourceHeight))
		w.putUvarint(uint64(p.cellXOffset))
		w.putUvarint(uint64(p.cellYOffset))
		w.putVarint(int64(p.zIndex))
	}

	anims := make([]uint32, 0, len(g.kittyAnimations))
	for id := range g.kittyAnimations {
		anims = append(anims, id)
	}
	slices.Sort(anims)
	putTableCount(w, len(anims))
	for _, id := range anims {
		anim := g.kittyAnimations[id]
		w.putUvarint(uint64(id))
		w.putUvarint(uint64(anim.rootGapMS))
		putBudgetBytes(w, anim.rootPixels, budget)
		putTableCount(w, len(anim.frames))
		for _, frame := range anim.frames {
			w.putUvarint(uint64(frame.gapMS))
			putBudgetBytes(w, frame.data, budget)
		}
		w.putUvarint(uint64(anim.currentIdx))
	}
	idsImplicit := make([]uint32, 0, len(g.kittyImplicit))
	for id := range g.kittyImplicit {
		idsImplicit = append(idsImplicit, id)
	}
	slices.Sort(idsImplicit)
	putTableCount(w, len(idsImplicit))
	for _, id := range idsImplicit {
		w.putUvarint(uint64(id))
	}
}

// getGraphicsScreen reads one screen's graphics state; playback restarts paused at the saved frame.
func getGraphicsScreen(r *stateReader, budget *int) (graphicsScreen, error) {
	var g graphicsScreen
	count := int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	for range count {
		p := graphics.PlacedImage{}
		p.AnchorCol = int(r.varint())
		p.AnchorRow = int(r.varint())
		p.ID = graphics.NewGraphicID(r.uvarint())
		p.MoveAfter = r.byteVal()
		p.CellXOffset = uint32(r.uvarint())
		p.CellYOffset = uint32(r.uvarint())
		p.ZIndex = int32(r.varint())
		layer := graphics.ImageLayer(r.byteVal())
		if layer > graphics.ImageLayerAboveText {
			return g, r.bad()
		}
		if p.MoveAfter > 4 {
			return g, r.bad()
		}
		p.Layer = layer
		gd, err := getGraphicData(r, budget)
		if err != nil {
			return g, err
		}
		p.Data = gd
		g.graphics = append(g.graphics, p)
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyImages = make(map[uint32]graphics.GraphicData, count)
	}
	for range count {
		id := r.uint32Val()
		gd, err := getGraphicData(r, budget)
		if err != nil {
			return g, err
		}
		g.kittyImages[id] = gd
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyImageNumbers = make(map[uint32]uint32, count)
	}
	for range count {
		number := r.uint32Val()
		g.kittyImageNumbers[number] = r.uint32Val()
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyVirtualPlacements = make(map[kittyVPKey]kittyVirtualPlacement, count)
	}
	for range count {
		p := kittyVirtualPlacement{
			imageID:      r.uint32Val(),
			placementID:  r.uint32Val(),
			columns:      r.uint32Val(),
			rows:         r.uint32Val(),
			sourceX:      r.uint32Val(),
			sourceY:      r.uint32Val(),
			sourceWidth:  r.uint32Val(),
			sourceHeight: r.uint32Val(),
			cellXOffset:  r.uint32Val(),
			cellYOffset:  r.uint32Val(),
			zIndex:       int32(r.varint()),
		}
		g.kittyVirtualPlacements[kittyVPKey{imageID: p.imageID, placementID: p.placementID}] = p
	}

	count = int(r.uvarint())
	if count < 0 || count > stateMaxTable {
		return g, r.bad()
	}
	if count > 0 {
		g.kittyAnimations = make(map[uint32]*kittyAnimation, count)
	}
	for range count {
		id := r.uint32Val()
		img, exists := g.kittyImages[id]
		wantLen := 0
		if exists {
			wantLen = img.Width * img.Height * img.ColorType.BytesPerPixel()
		}
		anim := &kittyAnimation{rootGapMS: r.uint32Val()}
		root := append([]byte(nil), r.bytes(*budget)...)
		if r.err {
			return g, r.bad()
		}
		*budget -= len(root)
		if *budget < 0 {
			return g, r.bad()
		}
		if !exists || len(root) != wantLen {
			return g, r.bad()
		}
		anim.rootPixels = root
		frameCount := int(r.uvarint())
		if frameCount < 0 || frameCount > stateMaxTable || frameCount > len(r.buf)-r.off || (wantLen == 0 && frameCount > 0) {
			return g, r.bad()
		}
		anim.frames = make([]kittyAnimFrame, 0, min(frameCount, 8))
		for range frameCount {
			frame := kittyAnimFrame{gapMS: r.uint32Val()}
			frame.data = append([]byte(nil), r.bytes(*budget)...)
			if r.err {
				return g, r.bad()
			}
			*budget -= len(frame.data)
			if *budget < 0 {
				return g, r.bad()
			}
			if len(frame.data) != wantLen {
				return g, r.bad()
			}
			anim.frames = append(anim.frames, frame)
		}
		idx := r.uint32Val()
		if r.err || idx > uint32(len(anim.frames)) {
			return g, r.bad()
		}
		anim.currentIdx = idx
		g.kittyAnimations[id] = anim
	}
	implicitCount := int(r.uvarint())
	if implicitCount < 0 || implicitCount > stateMaxTable {
		return g, r.bad()
	}
	if implicitCount > 0 {
		g.kittyImplicit = make(map[uint32]struct{}, implicitCount)
	}
	for range implicitCount {
		g.kittyImplicit[r.uint32Val()] = struct{}{}
	}
	if r.err {
		return g, r.bad()
	}
	return g, nil
}
