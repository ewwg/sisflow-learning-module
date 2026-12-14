// tools/normalize.mjs

const RULES = {
    material: [
        [/faux leather|pleather|leather-look/i, "leather"],
        [/leather/i,                            "leather"],
        [/denim|chambray|jean\b/i,              "denim"],
        [/corduroy/i,                           "corduroy"],
        [/velvet|velveteen/i,                   "velvet"],
        [/tweed/i,                              "tweed"],
        [/metallic|lurex|sequin/i,              "metallic"],
        [/satin|silky|silk/i,                   "satin"],
        [/chiffon|georgette/i,                  "chiffon"],
        [/lace|broderie|eyelet/i,               "lace"],
        [/mesh|net\b/i,                         "mesh"],
        [/crochet|openwork/i,                   "crochet"],
        [/gauze|crinkle/i,                      "gauze"],
        [/wool|mohair/i,                        "wool"],
        [/linen/i,                              "linen"],
        [/fleece|sweat|terry|flannel/i,         "fleece"],
        [/knit|ribbed/i,                        "knit"],
        [/jersey/i,                             "jersey"],
        [/cotton/i,                             "cotton"],
        [/woven|poplin|twill|canvas|suiting/i,  "woven"],
        [/synthetic|poly|nylon|acrylic|lycra|spandex|viscose|modal|rayon|scuba|ponte/i, "synthetic"],
        [/swim/i,                               "synthetic"],
    ],

    neckline: [
        [/one[- ]shoulder|asymmetric.*shoulder/i, "one_shoulder"],
        [/mock neck|fitted mock/i,                "mock_neck"],
        [/turtleneck|polo/i,                      "turtleneck"],
        [/halter/i,                               "halter"],
        [/strapless|bandeau/i,                    "strapless"],
        [/sweetheart/i,                           "cowl"],
        [/cowl|draped cowl/i,                     "cowl"],
        [/hooded|hood\b/i,                        "hooded"],
        [/boat\b|bateau/i,                        "boat"],
        [/square/i,                               "square"],
        [/scoop/i,                                "scoop"],
        [/v[- ]?neck|v-neckline|v-neck|deep v\b|plunging/i, "v_neck"],
        [/surplice/i,                             "v_neck"],
        [/notch/i,                                "collared"],
        [/collared|lapel|shirt collar|band collar/i, "collared"],
        [/crew/i,                                 "crew"],
        [/round/i,                                "round"],
    ],

    sleeves: [
        [/strapless|bandeau/i,                    "sleeveless"],
        [/sleeveless|tank|spaghetti|thin strap/i, "sleeveless"],
        [/three[- ]quarter|elbow[- ]length/i,     "three_quarter"],
        [/dolman|batwing|kimono/i,                "dolman"],
        [/balloon|blouson|voluminous|bishop/i,    "balloon"],
        [/flutter|ruffle|frill/i,                 "flutter"],
        [/puff|puffed|puff[- ]sleeve/i,           "puff"],
        [/cap[- ]sleeve|cap\b/i,                  "cap"],
        [/long\b/i,                               "long"],
        [/short\b/i,                              "short"],
        [/wide\b/i,                               "wide"],
    ],

    waist_design: [
        [/paperbag/i,                             "paperbag"],
        [/smocked|shirred/i,                      "smocked"],
        [/corset/i,                               "seamed"],
        [/belt|self[- ]tie|tie[- ]belt|tie at waist/i, "belted"],
        [/drawstring|string tie/i,                "drawstring"],
        [/elastic/i,                              "elastic"],
        [/high[- ]?rise|high[- ]waistband|high waist|very high/i, "high"],
        [/mid[- ]high|mid[- ]rise|mid[- ]waistband|mid waist/i,   "mid"],
        [/low[- ]rise|low[- ]waistband|low waist/i,               "low"],
        [/empire/i,                               "empire"],
        [/wrap|crossover/i,                       "wrap"],
        [/seam|seamed|fitted waist|natural waist|yoke/i, "seamed"],
    ],

    hem: [
        [/raw|frayed/i,                       "raw"],
        [/ribbed/i,                           "ribbed"],
        [/scalloped/i,                        "scalloped"],
        [/asymmetric|asymmetrical/i,          "asymmetric"],
        [/cropped|crop\b/i,                   "cropped"],
        [/wide|pooling|floor/i,               "wide"],
        [/curved|shaped|hi[- ]low/i,          "curved"],
        [/straight/i,                         "straight"],
    ],

    body_position: [
        [/walk/i,                             "walking"],
        [/seated|sitting/i,                   "seated"],
        [/lying/i,                            "lying"],
        [/jump/i,                             "jumping"],
        [/stand|upright/i,                    "standing"],
    ],
};

export function normalize(conceptId, raw) {
    if (!raw || typeof raw !== "string") return null;
    const rules = RULES[conceptId];
    if (!rules) return raw;
    const s = raw.trim();
    for (const [re, canonical] of rules) {
        if (re.test(s)) return canonical;
    }
    return null;
}