package replay

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

func parseInstant(text string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, text)
}

// validateRecord 拒绝与研究记录的图表形状不符的记录。
func validateRecord(display string, line int64, record JSONValue) error {
	kindPointer := jsonTextOrNull(record, "kind")
	if kindPointer == nil || (*kindPointer != "topology" && *kindPointer != "alternative") {
		return corrupt(display, line, "记录 kind "+record.Get("kind").GsonCompact()+" 不是 topology 或 alternative")
	}
	kind := *kindPointer
	where := kind + " record field "
	for _, field := range []string{"dataset", "section", "mode", "grammar", "detector", "partition", "asOfTime",
		"status"} {
		if jsonTextOrNull(record, field) == nil {
			return corrupt(display, line, where+field+" 缺失或不是字符串")
		}
		if record.Get(field).String() == "" {
			return corrupt(display, line, where+field+" 为空白")
		}
	}
	status := jsonText(record, "status")
	statuses := topologyStatuses
	if kind == "alternative" {
		statuses = alternativeStatuses
	}
	if !statuses[status] {
		return corrupt(display, line, where+"status "+record.Get("status").GsonCompact()+" 不是 "+kind+" 状态")
	}
	for _, field := range []string{"nullBlockLength", "nullMemberIndex", "asOfIndex"} {
		if _, err := record.Get(field).Int(); err != nil {
			return corrupt(display, line, where+field+" 缺失或不是精确整数")
		}
	}
	asOfIndex, _ := record.Get("asOfIndex").Int()
	direction := record.Get("direction")
	if direction.Kind() != JSONNull && direction.Kind() != JSONString {
		return corrupt(display, line, where+"direction 缺失、不是字符串或 null")
	}
	if kind == "topology" {
		if direction.Kind() == JSONString && !isWaveDirection(direction.String()) {
			return corrupt(display, line, where+"direction 必须是波浪方向")
		}
		if direction.Kind() == JSONNull && status == "FORMING" {
			return corrupt(display, line, where+"direction 在 FORMING 时不能为 null")
		}
	} else if direction.Kind() == JSONString {
		return corrupt(display, line, where+"alternative 结果的 direction 必须为 null")
	}
	if err := requireTexts(record, "activeRules", where); err != nil {
		return err
	}
	if bar := record.Get("bar"); bar.Kind() == JSONObject {
		for _, field := range []string{"begin", "end", "open", "high", "low", "close", "volume"} {
			if jsonTextOrNull(bar, field) == nil {
				return corrupt(display, line, where+"bar."+field+" 缺失或不是字符串")
			}
		}
		if _, err := parseInstant(bar.Get("begin").String()); err != nil {
			return corrupt(display, line, where+"bar begin/end 不是 ISO-8601 时刻")
		}
		if _, err := parseInstant(bar.Get("end").String()); err != nil {
			return corrupt(display, line, where+"bar begin/end 不是 ISO-8601 时刻")
		}
	}
	pivots := record.Get("pivots")
	if pivots.Kind() != JSONArray {
		return corrupt(display, line, where+"pivots 缺失或不是数组")
	}
	visiblePrices := make([]decimal.Decimal, 0, len(pivots.Items()))
	confirmedPivotCount := 0
	for i, element := range pivots.Items() {
		at := where + "pivots[" + itoa(i) + "]"
		if element.Kind() != JSONObject {
			return corrupt(display, line, at+" 不是对象")
		}
		price, err := requirePlacement(display, line, element, at)
		if err != nil {
			return err
		}
		visiblePrices = append(visiblePrices, price)
		pivotIndex, err := element.Get("index").Int()
		if err != nil {
			return corrupt(display, line, at+".index 缺失或不是精确整数")
		}
		confirmation, err := element.Get("confirmationIndex").Int()
		if err != nil {
			return corrupt(display, line, at+".confirmationIndex 缺失或不是精确整数")
		}
		if confirmation < pivotIndex {
			return corrupt(display, line, at+".confirmationIndex 不能早于 index")
		}
		if confirmation <= asOfIndex {
			confirmedPivotCount++
		}
		if i > 0 {
			previous := pivots.Items()[i-1]
			previousIndex, _ := previous.Get("index").Int()
			if pivotIndex <= previousIndex {
				return corrupt(display, line, at+".index 在可见枢轴视图中必须严格递增")
			}
			previousConfirmation, _ := previous.Get("confirmationIndex").Int()
			if confirmation <= asOfIndex && previousConfirmation <= asOfIndex &&
				jsonText(element, "type") == jsonText(previous, "type") {
				return corrupt(display, line, at+".type 在可见枢轴视图中必须交替")
			}
		}
	}
	candidates := record.Get("candidates")
	if candidates.Kind() != JSONArray {
		return corrupt(display, line, where+"candidates 缺失或不是数组")
	}
	if kind == "topology" {
		count := len(candidates.Items())
		if count > 64 || (status == "COMPLETE" && count != 1) || (status == "AMBIGUOUS" && count < 2) ||
			(status != "COMPLETE" && status != "AMBIGUOUS" && count != 0) {
			return corrupt(display, line,
				where+"candidates 必须与状态匹配（COMPLETE: 1，AMBIGUOUS: 2-64，其余状态: 0）")
		}
	}
	requiredPivots := 0
	candidateKeys := map[string]bool{}
	trackKeys := len(candidates.Items()) > 1
	for i, element := range candidates.Items() {
		at := where + "candidates[" + itoa(i) + "]"
		if element.Kind() != JSONObject {
			return corrupt(display, line, at+" 不是对象")
		}
		for _, field := range []string{"candidateKey", "version", "direction"} {
			if jsonTextOrNull(element, field) == nil {
				return corrupt(display, line, at+"."+field+" 缺失或不是字符串")
			}
		}
		placement := element.Get("placement")
		if placement.Kind() != JSONArray {
			return corrupt(display, line, at+".placement 缺失或不是数组")
		}
		placementPrices := make([]decimal.Decimal, 0, len(placement.Items()))
		for p, point := range placement.Items() {
			price, err := requirePlacement(display, line, point, at+".placement["+itoa(p)+"]")
			if err != nil {
				return err
			}
			placementPrices = append(placementPrices, price)
		}
		rules := element.Get("rules")
		if rules.Kind() != JSONArray {
			return corrupt(display, line, at+".rules 缺失或不是数组")
		}
		for r, ruleElement := range rules.Items() {
			ruleAt := at + ".rules[" + itoa(r) + "]"
			if ruleElement.Kind() != JSONObject {
				return corrupt(display, line, ruleAt+" 不是对象")
			}
			for _, field := range []string{"id", "state", "explanation"} {
				if jsonTextOrNull(ruleElement, field) == nil {
					return corrupt(display, line, ruleAt+"."+field+" 缺失或不是字符串")
				}
			}
			if !evidenceStates[jsonText(ruleElement, "state")] {
				return corrupt(display, line, ruleAt+".state "+ruleElement.Get("state").GsonCompact()+" 不是已记录的规则状态")
			}
			score := ruleElement.Get("score")
			if score.Kind() != JSONNull && score.Kind() != JSONNumber {
				return corrupt(display, line, ruleAt+".score 缺失、不是数字或 null")
			}
			if err := requireTexts(ruleElement, "observations", ruleAt+"."); err != nil {
				return err
			}
		}
		var identity strings.Builder
		identity.WriteString(jsonText(record, "grammar") + "|" + jsonText(element, "direction"))
		for _, point := range placement.Items() {
			index, _ := point.Get("index").Int()
			identity.WriteString("|" + itoa(index) + ":" + jsonText(point, "type") + ":" + jsonText(point, "price"))
		}
		key := SHA256Hex([]byte(identity.String()))[:32]
		if key != jsonText(element, "candidateKey") {
			return corrupt(display, line, at+".candidateKey 与记录的候选不符")
		}
		if trackKeys {
			if candidateKeys[key] {
				return corrupt(display, line, at+".candidateKey 重复了保留的候选")
			}
			candidateKeys[key] = true
		}
		if key+"@"+SHA256Hex([]byte(rules.GsonCompact()))[:32] != jsonText(element, "version") {
			return corrupt(display, line, at+".version 与记录的规则证据不符")
		}
		activeRules := record.Get("activeRules")
		if len(rules.Items()) != len(activeRules.Items()) {
			return corrupt(display, line, at+".rules 必须在数量和顺序上与 activeRules 匹配")
		}
		for r := range len(rules.Items()) {
			rule := rules.Items()[r]
			ruleAt := at + ".rules[" + itoa(r) + "]"
			if !JSONEquals(rule.Get("id"), activeRules.Items()[r]) {
				return corrupt(display, line, ruleAt+".id 与 activeRules["+itoa(r)+"] 不匹配")
			}
			score := rule.Get("score")
			if score.Kind() == JSONNumber {
				value, err := score.Decimal()
				if err != nil {
					return corrupt(display, line, ruleAt+".score 不是受支持的有限数字")
				}
				if jsonText(rule, "state") != "PASS" || value.Sign() < 0 || value.Cmp(decimal.NewFromInt(1)) > 0 {
					return corrupt(display, line, ruleAt+".score 只能在 PASS 时给出且必须位于 [0, 1]")
				}
			}
		}
		if !isWaveDirection(jsonText(element, "direction")) {
			return corrupt(display, line, at+".direction 不是波浪方向")
		}
		if requiredPivots == 0 {
			pivotsNeeded, grammarErr := requireGrammar(display, line, record, where)
			if grammarErr != nil {
				return grammarErr
			}
			requiredPivots = pivotsNeeded
		}
		if len(placement.Items()) != requiredPivots {
			return corrupt(display, line, at+".placement 需要 "+itoa(requiredPivots)+" 个枢轴")
		}
		for p := 1; p < len(placement.Items()); p++ {
			previous, current := placement.Items()[p-1], placement.Items()[p]
			previousIndex, _ := previous.Get("index").Int()
			currentIndex, _ := current.Get("index").Int()
			if currentIndex <= previousIndex || jsonText(current, "type") == jsonText(previous, "type") {
				return corrupt(display, line, at+".placement 必须严格有序且枢轴交替")
			}
		}
		bullish := jsonText(element, "direction") == "BULLISH"
		corrective := jsonText(record, "grammar") == "CORRECTIVE_3"
		startsLow := bullish != corrective
		if startsLow != (jsonText(placement.Items()[0], "type") == "LOW") {
			return corrupt(display, line, at+".placement 的起点类型与语法和方向不符")
		}
		for p := 1; p < len(placement.Items()); p++ {
			leg := p - 1
			rising := (map[bool]bool{true: leg == 1, false: leg%2 == 0}[corrective]) == bullish
			change := placementPrices[p].Cmp(placementPrices[p-1])
			if rising && change <= 0 || !rising && change >= 0 {
				return corrupt(display, line,
					at+".placement["+itoa(p)+"] 必须按其语法的期望方向严格移动")
			}
		}
		visibleIndex := 0
		for p := range len(placement.Items()) {
			placed := placement.Items()[p]
			index, _ := placed.Get("index").Int()
			if p > 0 {
				visibleIndex++
			}
			for visibleIndex < len(pivots.Items()) {
				pivotIndex, _ := pivots.Items()[visibleIndex].Get("index").Int()
				if pivotIndex >= index {
					break
				}
				if p > 0 {
					confirmation, _ := pivots.Items()[visibleIndex].Get("confirmationIndex").Int()
					if confirmation <= asOfIndex {
						return corrupt(display, line,
							at+".placement["+itoa(p)+"] 必须紧随前一个可见枢轴")
					}
				}
				visibleIndex++
			}
			if visibleIndex == len(pivots.Items()) {
				return corrupt(display, line, at+".placement["+itoa(p)+"] 与可见枢轴不匹配")
			}
			pivotIndex, _ := pivots.Items()[visibleIndex].Get("index").Int()
			pivotPrice, _ := visiblePrices[visibleIndex].Float64()
			placementPrice, _ := placementPrices[p].Float64()
			if pivotIndex != index || jsonText(pivots.Items()[visibleIndex], "type") != jsonText(placed, "type") ||
				pivotPrice != placementPrice {
				return corrupt(display, line, at+".placement["+itoa(p)+"] 与可见枢轴不匹配")
			}
		}
	}
	if kind == "topology" {
		if requiredPivots == 0 {
			var err error
			requiredPivots, err = requireGrammar(display, line, record, where)
			if err != nil {
				return err
			}
		}
		insufficient := status == "INSUFFICIENT_HISTORY"
		if insufficient && confirmedPivotCount >= 2 || !insufficient && len(pivots.Items()) < 2 {
			return corrupt(display, line, where+"status "+status+" 与已确认/捕获的枢轴历史冲突")
		}
		if status == "COMPLETE" {
			if direction.Kind() == JSONNull ||
				!JSONEquals(direction, candidates.Items()[0].Get("direction")) {
				return corrupt(display, line, where+"direction 必须与 COMPLETE 候选一致")
			}
		} else if status != "FORMING" && direction.Kind() == JSONString {
			return corrupt(display, line, where+"direction 在 "+status+" 时必须为 null")
		}
	}
	if err := requireTexts(record, "labels", where); err != nil {
		return err
	}
	labels := map[string]bool{}
	recordedLabels := record.Get("labels").Items()
	for i, label := range recordedLabels {
		if labels[label.String()] {
			return corrupt(display, line, where+"labels["+itoa(i)+"] 重复了标签")
		}
		labels[label.String()] = true
	}
	var expectedLabels map[string]bool
	if kind == "topology" {
		var err error
		expectedLabels, err = topologyLabels(display, line, record, pivots, visiblePrices, candidates, requiredPivots, where)
		if err != nil {
			return err
		}
	} else {
		var err error
		expectedLabels, err = alternativeLabels(display, line, record, pivots, visiblePrices, where)
		if err != nil {
			return err
		}
	}
	if len(labels) != len(expectedLabels) {
		return corrupt(display, line, where+"labels 与记录的结果不符")
	}
	for label := range labels {
		if !expectedLabels[label] {
			return corrupt(display, line, where+"labels 与记录的结果不符")
		}
	}
	return nil
}

func topologyLabels(display string, line int64, record, pivots JSONValue, prices []decimal.Decimal,
	candidates JSONValue, requiredPivots int, where string) (map[string]bool, error) {
	status := jsonText(record, "status")
	formingStart, err := record.Get("formingStartBarIndex").Int()
	if err != nil {
		return nil, corrupt(display, line, where+"formingStartBarIndex 缺失或不是精确整数")
	}
	formingEnd, err := record.Get("formingEndBarIndex").Int()
	if err != nil {
		return nil, corrupt(display, line, where+"formingEndBarIndex 缺失或不是精确整数")
	}
	if jsonTextOrNull(record, "explanation") == nil {
		return nil, corrupt(display, line, where+"explanation 缺失或不是字符串")
	}
	asOfIndex, _ := record.Get("asOfIndex").Int()
	if status == "FORMING" {
		if formingStart < 0 || formingEnd < formingStart || formingEnd > asOfIndex {
			return nil, corrupt(display, line, where+"formingStartBarIndex/formingEndBarIndex 必须在 as-of 视图内有序")
		}
		startPosition, endPosition, suffixSize := -1, -1, 0
		for p, pivot := range slices.Backward(pivots.Items()) {

			pivotIndex, _ := pivot.Get("index").Int()
			confirmation, _ := pivot.Get("confirmationIndex").Int()
			if pivotIndex > formingEnd && confirmation > asOfIndex {
				continue
			}
			if endPosition < 0 {
				endPosition = p
			}
			if pivotIndex < formingStart {
				break
			}
			suffixSize++
			if pivotIndex == formingStart {
				startPosition = p
				break
			}
		}
		if startPosition < 0 || endPosition < 0 {
			return nil, corrupt(display, line,
				where+"formingStartBarIndex/formingEndBarIndex 必须标识连续的尾部后缀")
		}
		endIndex, _ := pivots.Items()[endPosition].Get("index").Int()
		if endIndex != formingEnd || suffixSize < 3 || suffixSize >= requiredPivots {
			return nil, corrupt(display, line, where+
				"formingStartBarIndex/formingEndBarIndex 必须标识 3 到 "+itoa(requiredPivots-1)+
				" 个捕获枢轴的连续尾部后缀；只有未来确认的枢轴可以跟在声明的结束之后")
		}
		direction := record.Get("direction")
		bullish := direction.Kind() == JSONString && direction.String() == "BULLISH"
		corrective := jsonText(record, "grammar") == "CORRECTIVE_3"
		if (bullish != corrective) != (jsonText(pivots.Items()[startPosition], "type") == "LOW") {
			return nil, corrupt(display, line, where+"forming 后缀的起点类型与其方向不符")
		}
		previous := startPosition
		leg := 0
		for p := startPosition + 1; p <= endPosition; p++ {
			pivot := pivots.Items()[p]
			rising := (map[bool]bool{true: leg == 1, false: leg%2 == 0}[corrective]) == bullish
			change := prices[p].Cmp(prices[previous])
			if jsonText(pivot, "type") == jsonText(pivots.Items()[previous], "type") ||
				(rising && change <= 0 || !rising && change >= 0) {
				return nil, corrupt(display, line, where+"forming 后缀必须与其语法和方向匹配")
			}
			previous = p
			leg++
		}
	} else if formingStart != -1 || formingEnd != -1 {
		return nil, corrupt(display, line, where+"formingStartBarIndex/formingEndBarIndex 在 FORMING 之外必须均为 -1")
	}
	switch status {
	case "COMPLETE", "AMBIGUOUS":
		labels := map[string]bool{}
		for _, element := range candidates.Items() {
			placement := element.Get("placement").Items()
			firstIndex, _ := placement[0].Get("index").Int()
			lastIndex, _ := placement[len(placement)-1].Get("index").Int()
			labels[jsonText(element, "direction")+":"+itoa(firstIndex)+"-"+itoa(lastIndex)] = true
		}
		return labels, nil
	case "FORMING":
		direction := record.Get("direction")
		directionText := ""
		if direction.Kind() == JSONString {
			directionText = direction.String()
		}
		return map[string]bool{"forming:" + directionText + ":" + itoa(formingStart) + "-" + itoa(formingEnd): true}, nil
	case "INVALIDATED":
		return map[string]bool{"invalidated:" + jsonText(record, "explanation"): true}, nil
	case "INSUFFICIENT_HISTORY":
		return map[string]bool{"insufficient-history": true}, nil
	case "NO_MATCH":
		return map[string]bool{}, nil
	default:
		return nil, corrupt(display, line, where+"status 不是拓扑状态")
	}
}

func alternativeLabels(display string, line int64, record, pivots JSONValue, prices []decimal.Decimal,
	where string) (map[string]bool, error) {
	grammar := jsonText(record, "grammar")
	status := jsonText(record, "status")
	if grammar == "change-point-baseline" {
		if len(pivots.Items()) != 0 {
			return nil, corrupt(display, line, where+"pivots 在 change-point-baseline 时必须为空")
		}
		asOfIndex, _ := record.Get("asOfIndex").Int()
		switch status {
		case "insufficient-history":
			return map[string]bool{"insufficient-history": true}, nil
		case "complete":
			return map[string]bool{"change@" + itoa(asOfIndex): true}, nil
		case "no-match":
			return map[string]bool{"stable": true}, nil
		default:
			return nil, corrupt(display, line, where+"status 不是 change-point-baseline 的结果")
		}
	}
	segmentLegs := 0
	switch grammar {
	case "3+3":
		segmentLegs = 3
	case "5+5":
		segmentLegs = 5
	case "MOTIVE_5", "CORRECTIVE_3", "CYCLE_5_3":
		return nil, corrupt(display, line, where+"grammar 是拓扑语法但 kind 为 alternative")
	default:
		return nil, corrupt(display, line, where+"grammar 不是受支持的 alternative 语法")
	}
	labels := map[string]bool{}
	expectedStatus := ""
	if len(pivots.Items()) < 2 {
		expectedStatus = "insufficient-history"
		labels["insufficient-history"] = true
	} else {
		required := segmentLegs*2 + 1
		horizon := max(0, len(pivots.Items())-required)
		for start := range len(pivots.Items()) - required + 1 {
			if start+required-1 >= horizon && matchesAlternative(pivots, prices, start, required, segmentLegs, true) {
				firstIndex, _ := pivots.Items()[start].Get("index").Int()
				lastIndex, _ := pivots.Items()[start+required-1].Get("index").Int()
				labels[itoa(firstIndex)+"-"+itoa(lastIndex)] = true
			}
		}
		if len(labels) > 0 {
			expectedStatus = "complete"
			if len(labels) > 1 {
				expectedStatus = "ambiguous"
			}
		} else {
			for suffix := min(len(pivots.Items()), segmentLegs*2); suffix >= segmentLegs+1; suffix-- {
				start := len(pivots.Items()) - suffix
				if matchesAlternative(pivots, prices, start, suffix, segmentLegs, false) {
					direction := "BEARISH"
					if jsonText(pivots.Items()[start], "type") == "LOW" {
						direction = "BULLISH"
					}
					firstIndex, _ := pivots.Items()[start].Get("index").Int()
					lastIndex, _ := pivots.Items()[len(pivots.Items())-1].Get("index").Int()
					labels[direction+":"+itoa(firstIndex)+"-"+itoa(lastIndex)] = true
				}
			}
			if len(labels) == 0 {
				expectedStatus = "no-match"
				labels["no-match"] = true
			} else {
				expectedStatus = "forming"
				if len(labels) > 1 {
					expectedStatus = "ambiguous"
				}
			}
		}
	}
	if status != expectedStatus {
		return nil, corrupt(display, line, where+"status 与可见枢轴不符：期望 "+expectedStatus)
	}
	return labels, nil
}

func matchesAlternative(pivots JSONValue, prices []decimal.Decimal, start, count, segmentLegs int,
	complete bool) bool {
	bullish := jsonText(pivots.Items()[start], "type") == "LOW"
	for leg := range count - 1 {
		if jsonText(pivots.Items()[start+leg], "type") == jsonText(pivots.Items()[start+leg+1], "type") {
			return false
		}
		signed := prices[start+leg+1].Cmp(prices[start+leg])
		if !bullish {
			signed = -signed
		}
		positive := leg%2 == 0
		if leg >= segmentLegs {
			positive = (leg-segmentLegs)%2 != 0
		}
		if signed == 0 {
			if complete || leg < count-2 {
				return false
			}
		} else if positive && signed < 0 || !positive && signed > 0 {
			return false
		}
	}
	junction := start + segmentLegs
	junctionType := jsonText(pivots.Items()[junction], "type")
	for previous := start; previous < junction; previous++ {
		if junctionType == jsonText(pivots.Items()[previous], "type") {
			change := prices[junction].Cmp(prices[previous])
			if junctionType == "HIGH" && change <= 0 || junctionType != "HIGH" && change >= 0 {
				return false
			}
		}
	}
	return true
}

func isWaveDirection(direction string) bool {
	return direction == "BULLISH" || direction == "BEARISH"
}

func requireGrammar(display string, line int64, record JSONValue, where string) (int, error) {
	switch jsonText(record, "grammar") {
	case "MOTIVE_5":
		return 6, nil
	case "CORRECTIVE_3":
		return 4, nil
	case "CYCLE_5_3":
		return 9, nil
	default:
		return 0, corrupt(display, line, where+"grammar 不是拓扑语法")
	}
}

func requirePlacement(display string, line int64, element JSONValue, at string) (decimal.Decimal, error) {
	if element.Kind() != JSONObject {
		return decimal.Decimal{}, corrupt(display, line, at+" 不是对象")
	}
	index, err := element.Get("index").Int()
	if err != nil {
		return decimal.Decimal{}, corrupt(display, line, at+".index 缺失或不是精确整数")
	}
	for _, field := range []string{"price", "type"} {
		if jsonTextOrNull(element, field) == nil {
			return decimal.Decimal{}, corrupt(display, line, at+"."+field+" 缺失或不是字符串")
		}
	}
	if index < 0 {
		return decimal.Decimal{}, corrupt(display, line, at+".index 必须非负")
	}
	placementType := jsonText(element, "type")
	if placementType != "HIGH" && placementType != "LOW" {
		return decimal.Decimal{}, corrupt(display, line, at+".type 必须为 HIGH 或 LOW")
	}
	price, err := decimal.NewFromString(jsonText(element, "price"))
	if err != nil {
		return decimal.Decimal{}, corrupt(display, line, at+".price 必须是受支持的有限数字")
	}
	return price, nil
}

func requireTexts(owner JSONValue, field, where string) error {
	array := owner.Get(field)
	if array.Kind() != JSONArray {
		return artifactError("%s%s 缺失或不是数组", where, field)
	}
	for i, element := range array.Items() {
		if element.Kind() != JSONString {
			return artifactError("%s%s[%d] 不是字符串", where, field, i)
		}
	}
	return nil
}

func jsonTextOrNull(object JSONValue, name string) *string {
	value := object.Get(name)
	if object.Kind() != JSONObject || value.IsNull() || value.Kind() == JSONNull {
		return nil
	}
	if value.Kind() != JSONString {
		return nil
	}
	text := value.String()
	return &text
}

func itoa(value int) string {
	return fmtInt(value)
}

func fmtInt(value int) string {
	return strconv.Itoa(value)
}
