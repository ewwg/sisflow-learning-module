package normalize

import (
	"regexp"
	"strings"
)

type Field string

const (
	FieldType        Field = "type"
	FieldMaterial    Field = "material"
	FieldFinish      Field = "finish"
	FieldSilhouette  Field = "silhouette"
	FieldOutfitShape Field = "shape"
	FieldLength      Field = "length"
	FieldWaist       Field = "waist_design"
	FieldNeckline    Field = "neckline"
	FieldSleeves     Field = "sleeves"
	FieldHem         Field = "hem"
	FieldCollar      Field = "collar"

	FieldColorTemp    Field = "color_temp"
	FieldColorDepth   Field = "color_depth"
	FieldColorSat     Field = "color_sat"
	FieldSmoothness   Field = "smoothness"
	FieldTransparency Field = "transparency"
	FieldFit          Field = "fit"
)

type rule struct {
	re    *regexp.Regexp
	canon string
}

var rules = map[Field][]rule{
	FieldType: {
		{regexp.MustCompile(`(?i)mini.?skirt|midi.?skirt|maxi.?skirt|pencil.?skirt|pleated.?skirt|tiered.?skirt|a-?line.?skirt|flare.?skirt|skater.?skirt|sweat.?skirt|skort|wrap.?skirt`), "skirt"},
		{regexp.MustCompile(`(?i)\bskirt\b`), "skirt"},
		{regexp.MustCompile(`(?i)shirtdress|shirt.?dress`), "dress"},
		{regexp.MustCompile(`(?i)\bdress\b|gown`), "dress"},
		{regexp.MustCompile(`(?i)flared.?jeans|skinny.?jeans|mom.?jeans|wide-?leg.?jeans|baggy.?jeans|bootcut.?jeans|straight.?jeans|cropped.?jeans|ripped.?jeans|distressed.?jeans|stacked.?jeans|barrel.?jeans|jeggings|\bjeans\b`), "jeans"},
		{regexp.MustCompile(`(?i)\bshorts\b|cutoffs?\b|biker.?short|bike.?short|bermuda`), "shorts"},
		{regexp.MustCompile(`(?i)\btrousers\b|\bpants\b|\bleggings\b|\bjoggers?\b|\bcargo\b|\bcapris?\b|\bculottes\b|\bchinos?\b|sweatpants|parachute`), "trousers"},
		{regexp.MustCompile(`(?i)\bjumpsuit\b|\bromper\b|\boveralls?\b|\bone-?piece\b`), "jumpsuit"},
		{regexp.MustCompile(`(?i)swimsuit|swim.?top|swim.?bottom|bikini`), "swimsuit"},
		{regexp.MustCompile(`(?i)\bblazer\b|\bjacket\b|\bshacket\b|\bcoat\b|\btrench\b|\bparka\b|\bvest\b`), "outerwear"},
		{regexp.MustCompile(`(?i)\bcardigan\b`), "cardigan"},
		{regexp.MustCompile(`(?i)\bsweatshirt\b|\bhoodie\b|\bsweater\b|\bshrug\b`), "sweater"},
		{regexp.MustCompile(`(?i)\bshirt\b`), "shirt"},
		{regexp.MustCompile(`(?i)\bblouse\b`), "blouse"},
		{regexp.MustCompile(`(?i)\bt-?shirt\b|\btee\b`), "tshirt"},
		{regexp.MustCompile(`(?i)\bbodysuit\b|\bbralette\b|\bbandeau\b|\bbikini\b`), "lingerie"},
		{regexp.MustCompile(`(?i)\btop\b|\bcami\b|\btank\b|\bcrop\b`), "top"},
	},

	FieldMaterial: {
		{regexp.MustCompile(`(?i)faux.?leather|pleather|leather`), "leather"},
		{regexp.MustCompile(`(?i)denim`), "denim"},
		{regexp.MustCompile(`(?i)corduroy`), "corduroy"},
		{regexp.MustCompile(`(?i)velvet`), "velvet"},
		{regexp.MustCompile(`(?i)tweed`), "tweed"},
		{regexp.MustCompile(`(?i)metallic|lurex|sequin`), "metallic"},
		{regexp.MustCompile(`(?i)satin|silky|silk`), "satin"},
		{regexp.MustCompile(`(?i)chiffon|georgette`), "chiffon"},
		{regexp.MustCompile(`(?i)lace|broderie|eyelet`), "lace"},
		{regexp.MustCompile(`(?i)mesh|\bnet\b`), "mesh"},
		{regexp.MustCompile(`(?i)crochet`), "crochet"},
		{regexp.MustCompile(`(?i)gauze|crinkle|seersucker`), "gauze"},
		{regexp.MustCompile(`(?i)wool|mohair`), "wool"},
		{regexp.MustCompile(`(?i)linen`), "linen"},
		{regexp.MustCompile(`(?i)fleece|sweat|terry|flannel`), "fleece"},
		{regexp.MustCompile(`(?i)jersey`), "jersey"},
		{regexp.MustCompile(`(?i)knit|ribbed`), "knit"},
		{regexp.MustCompile(`(?i)swim`), "synthetic"},
		{regexp.MustCompile(`(?i)cotton`), "cotton"},
		{regexp.MustCompile(`(?i)woven|poplin|twill|canvas|suiting|chambray`), "woven"},
		{regexp.MustCompile(`(?i)synthetic|poly|nylon|acrylic|lycra|spandex|viscose|modal|rayon|scuba|ponte|stretch`), "synthetic"},
	},

	FieldFinish: {
		{regexp.MustCompile(`(?i)semi-?gloss`), "semi_glossy"},
		{regexp.MustCompile(`(?i)gloss`), "glossy"},
		{regexp.MustCompile(`(?i)metallic`), "metallic"},
		{regexp.MustCompile(`(?i)satin|sheen|slight`), "satin"},
		{regexp.MustCompile(`(?i)wash|dye|rinse|fade|distress`), "washed"},
		{regexp.MustCompile(`(?i)plain|solid|clean|optic`), "matte"},
		{regexp.MustCompile(`(?i)brushed|heathered|textured|soft`), "textured"},
		{regexp.MustCompile(`(?i)matte|mat\b`), "matte"},
	},

	FieldSilhouette: {
		{regexp.MustCompile(`(?i)a[-_ ]?line`), "a_line"},
		{regexp.MustCompile(`(?i)hourglass`), "hourglass"},
		{regexp.MustCompile(`(?i)rectangle`), "rectangle"},
		{regexp.MustCompile(`(?i)column|straight`), "column"},
		{regexp.MustCompile(`(?i)trapezoid`), "trapezoid"},
		{regexp.MustCompile(`(?i)inverted.?triangle`), "inverted_triangle"},
		{regexp.MustCompile(`(?i)bodycon|body-?con|body-?hugging`), "bodycon"},
		{regexp.MustCompile(`(?i)oversized`), "oversized"},
		{regexp.MustCompile(`(?i)flared|flare`), "flared"},
		{regexp.MustCompile(`(?i)voluminous|voluminous`), "voluminous"},
		{regexp.MustCompile(`(?i)wrap`), "wrap"},
		{regexp.MustCompile(`(?i)fitted`), "fitted"},
		{regexp.MustCompile(`(?i)relaxed`), "relaxed"},
		{regexp.MustCompile(`(?i)loose`), "loose"},
	},

	FieldOutfitShape: {
		{regexp.MustCompile(`(?i)^unknown$`), "_skip"},
		{regexp.MustCompile(`(?i)a[-_ ]?line`), "a_line"},
		{regexp.MustCompile(`(?i)hourglass`), "hourglass"},
		{regexp.MustCompile(`(?i)rectangle`), "rectangle"},
		{regexp.MustCompile(`(?i)column|straight`), "column"},
		{regexp.MustCompile(`(?i)trapezoid`), "trapezoid"},
		{regexp.MustCompile(`(?i)inverted.?triangle`), "inverted_triangle"},
		{regexp.MustCompile(`(?i)bodycon|body-?con`), "bodycon"},
		{regexp.MustCompile(`(?i)oversized`), "oversized"},
	},

	FieldLength: {
		{regexp.MustCompile(`(?i)floor|maxi|ankle`), "maxi"},
		{regexp.MustCompile(`(?i)mini|micro|upper.?thigh`), "mini"},
		{regexp.MustCompile(`(?i)midi|mid-?length|mid-?calf|below knee|hip[-_ ]?length|hip\b`), "midi"},
		{regexp.MustCompile(`(?i)knee`), "knee"},
		{regexp.MustCompile(`(?i)cropped|crop\b`), "cropped"},
		{regexp.MustCompile(`(?i)thigh`), "thigh"},
		{regexp.MustCompile(`(?i)waist`), "waist"},
	},

	FieldWaist: {
		{regexp.MustCompile(`(?i)paperbag`), "paperbag"},
		{regexp.MustCompile(`(?i)smock|shirr`), "smocked"},
		{regexp.MustCompile(`(?i)low.?lace|low-?rise|low-?waist`), "low"},
		{regexp.MustCompile(`(?i)mid-?high|mid-?rise|mid-?waist`), "mid"},
		{regexp.MustCompile(`(?i)high-?rise|high-?waist|very high|high ruched|high wide`), "high"},
		{regexp.MustCompile(`(?i)belt|self-?tie|tie.?belt|tie at waist|sash|tie.?(bow|detail|knot)`), "belted"},
		
		
		{regexp.MustCompile(`(?i)drawstring|string tie`), "drawstring"},
		{regexp.MustCompile(`(?i)elastic`), "elastic"},
		{regexp.MustCompile(`(?i)empire`), "empire"},
		{regexp.MustCompile(`(?i)wrap|cross-?over|crossover`), "wrap"},
		{regexp.MustCompile(`(?i)ruched|ruching|gathered|peplum|drape|cinch`), "ruched"},
		{regexp.MustCompile(`(?i)corset`), "seamed"},
		{regexp.MustCompile(`(?i)seam|fitted waist|natural waist|yoke|fitted|contoured|flat|wide|button|scalloped|utility|cutouts?`), "seamed"},
		{regexp.MustCompile(`(?i)waistband|waist`), "seamed"},
	},

	FieldNeckline: {
		{regexp.MustCompile(`(?i)front not visible`), "_skip"},
		{regexp.MustCompile(`(?i)one-?shoulder|asymmetric.*shoulder`), "one_shoulder"},
		{regexp.MustCompile(`(?i)mock neck|fitted mock`), "mock_neck"},
		{regexp.MustCompile(`(?i)turtleneck`), "turtleneck"},
		{regexp.MustCompile(`(?i)halter`), "halter"},
		{regexp.MustCompile(`(?i)strapless|bandeau`), "strapless"},
		{regexp.MustCompile(`(?i)sweetheart`), "sweetheart"},
		{regexp.MustCompile(`(?i)cowl|draped`), "cowl"},
		{regexp.MustCompile(`(?i)hood`), "hooded"},
		{regexp.MustCompile(`(?i)boat|bateau`), "boat"},
		{regexp.MustCompile(`(?i)square`), "square"},
		{regexp.MustCompile(`(?i)scoop`), "scoop"},
		{regexp.MustCompile(`(?i)v[-_ ]?neck|deep v|plunging|surplice|v[-_ ]?back|open v|v open`), "v_neck"},
		{regexp.MustCompile(`(?i)keyhole`), "keyhole"},
		{regexp.MustCompile(`(?i)off-?shoulder`), "off_shoulder"},
		{regexp.MustCompile(`(?i)high ruffled|ruffle`), "ruffled"},
		{regexp.MustCompile(`(?i)high back|high collar|high neck`), "high"},
		{regexp.MustCompile(`(?i)notch|collared|lapel|shirt collar|band collar|polo|pointed collar|open collar|open front`), "collared"},
		{regexp.MustCompile(`(?i)crew`), "crew"},
		{regexp.MustCompile(`(?i)round`), "round"},
		{regexp.MustCompile(`(?i)straight`), "straight"},
		{regexp.MustCompile(`(?i)asymmetric`), "asymmetric"},
	},

	FieldSleeves: {
		{regexp.MustCompile(`(?i)strapless|bandeau`), "sleeveless"},
		{regexp.MustCompile(`(?i)sleeveless|tank|spaghetti|thin strap|shoulder strap|tie strap`), "sleeveless"},
		{regexp.MustCompile(`(?i)three-?quarter|elbow-?length`), "three_quarter"},
		{regexp.MustCompile(`(?i)dolman|batwing|kimono`), "dolman"},
		{regexp.MustCompile(`(?i)balloon|blouson|voluminous|bishop`), "balloon"},
		{regexp.MustCompile(`(?i)flutter|frill`), "flutter"},
		{regexp.MustCompile(`(?i)puff`), "puff"},
		{regexp.MustCompile(`(?i)\bcap\b|cap-?sleeve`), "cap"},
		{regexp.MustCompile(`(?i)\blong\b|full-?length`), "long"},
		{regexp.MustCompile(`(?i)\bshort\b`), "short"},
		{regexp.MustCompile(`(?i)\bwide\b`), "wide"},
	},

	FieldHem: {
		{regexp.MustCompile(`(?i)swim`), "straight"},
		{regexp.MustCompile(`(?i)(upper|above.?mid|mid).?thigh`), "cropped"},
		{regexp.MustCompile(`(?i)^(tucked into|twisted|visible)`), "_skip"},
		{regexp.MustCompile(`(?i)raw|frayed|distress`), "raw"},
		{regexp.MustCompile(`(?i)ribbed|banded|\bband\b`), "ribbed"},
		{regexp.MustCompile(`(?i)ruffle|frill|flounce`), "ruffled"},
		{regexp.MustCompile(`(?i)scalloped`), "scalloped"},
		{regexp.MustCompile(`(?i)asymmetric|hi-?low|uneven|high-?cut`), "asymmetric"},
		{regexp.MustCompile(`(?i)lettuce`), "lettuce"},
		{regexp.MustCompile(`(?i)fringe|tassel`), "fringe"},
		{regexp.MustCompile(`(?i)peplum`), "peplum"},
		{regexp.MustCompile(`(?i)wrap`), "wrap"},
		{regexp.MustCompile(`(?i)lace|openwork|crochet|contrasting|striped|trim`), "trimmed"},
		{regexp.MustCompile(`(?i)waistband|waist`), "waist"},
		{regexp.MustCompile(`(?i)cropped|crop\b|short`), "cropped"},
		{regexp.MustCompile(`(?i)slit|split`), "slit"},
		{regexp.MustCompile(`(?i)pleated|pleat`), "pleated"},
		{regexp.MustCompile(`(?i)flared|flare|trumpet|a-?line`), "flared"},
		{regexp.MustCompile(`(?i)curved|shaped`), "curved"},
		{regexp.MustCompile(`(?i)rolled|cuffed|turn-?up|turned-?up`), "cuffed"},
		{regexp.MustCompile(`(?i)elastic|cinched|jogger`), "elastic"},
		{regexp.MustCompile(`(?i)full-?length`), "full_length"},
		{regexp.MustCompile(`(?i)wide|pooling|floor|flowy|flowing|billowing|swing|layered|tiered|gathered|ruched`), "wide"},
		{regexp.MustCompile(`(?i)\bhip\b`), "hip"},
		{regexp.MustCompile(`(?i)clean|plain|fitted|narrow|slight|relaxed|straight|flippy`), "straight"},
	},

	FieldCollar: {
		{regexp.MustCompile(`(?i)hood`), "hood"},
		{regexp.MustCompile(`(?i)turtleneck|mock`), "mock"},
		{regexp.MustCompile(`(?i)lapel|blazer`), "lapel"},
		{regexp.MustCompile(`(?i)ribbed|neckband`), "ribbed"},
		{regexp.MustCompile(`(?i)fold-?down|turn-?down|folded|spread`), "fold_down"},
		{regexp.MustCompile(`(?i)shirt|pointed|classic`), "shirt"},
		{regexp.MustCompile(`(?i)stand`), "stand"},
		{regexp.MustCompile(`(?i)\bband\b`), "band"},
		{regexp.MustCompile(`(?i)crew`), "crew"},
		{regexp.MustCompile(`(?i)high`), "high"},
	},

	FieldColorTemp: {
		{regexp.MustCompile(`(?i)cool`), "cool"},
		{regexp.MustCompile(`(?i)warm`), "warm"},
		{regexp.MustCompile(`(?i)neutral`), "neutral"},
		{regexp.MustCompile(`(?i)mixed`), "_skip"},
	},

	FieldColorDepth: {
		{regexp.MustCompile(`(?i)^light$|light`), "light"},
		{regexp.MustCompile(`(?i)dark`), "dark"},
		{regexp.MustCompile(`(?i)medium`), "medium"},
		{regexp.MustCompile(`(?i)mixed`), "_skip"},
	},

	FieldColorSat: {
		{regexp.MustCompile(`(?i)^muted$|muted`), "muted"},
		{regexp.MustCompile(`(?i)saturated`), "saturated"},
		{regexp.MustCompile(`(?i)vivid`), "vivid"},
		{regexp.MustCompile(`(?i)soft`), "muted"},
	},

	FieldSmoothness: {
		{regexp.MustCompile(`(?i)smooth`), "smooth"},
		{regexp.MustCompile(`(?i)textured`), "textured"},
		{regexp.MustCompile(`(?i)rough`), "rough"},
		{regexp.MustCompile(`(?i)unknown`), "_skip"},
	},

	FieldTransparency: {
		{regexp.MustCompile(`(?i)opaque`), "opaque"},
		{regexp.MustCompile(`(?i)semi[-_ ]?sheer|semi[-_ ]?transparent`), "semi_sheer"},
		{regexp.MustCompile(`(?i)^sheer$|sheer`), "sheer"},
		{regexp.MustCompile(`(?i)unknown`), "_skip"},
	},

	FieldFit: {
		{regexp.MustCompile(`(?i)bodycon|body-?con`), "bodycon"},
		{regexp.MustCompile(`(?i)oversized`), "oversized"},
		{regexp.MustCompile(`(?i)fitted`), "fitted"},
		{regexp.MustCompile(`(?i)relaxed`), "relaxed"},
		{regexp.MustCompile(`(?i)loose`), "loose"},
		{regexp.MustCompile(`(?i)straight`), "straight"},
		{regexp.MustCompile(`(?i)unknown`), "_skip"},
	},
}

func Value(field Field, raw string) string {
	if raw == "" {
		return ""
	}
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	rs, ok := rules[field]
	if !ok {
		return s
	}
	for _, r := range rs {
		if r.re.MatchString(s) {
			return r.canon
		}
	}
	return ""
}

func IsSkip(canon string) bool {
	return canon == "_skip"
}