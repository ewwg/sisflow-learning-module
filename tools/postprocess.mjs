/**
 * postprocess.mjs — нормализация JSON v5.9 после Mistral (v3.8).
 */

import { readFileSync, writeFileSync, readdirSync, statSync, mkdirSync, existsSync } from "fs";
import { join, basename } from "path";
import { jsonrepair } from "jsonrepair";
import { parse as parseJsonc } from "jsonc-parser";

const [, , srcArg, dstArg] = process.argv;
if (!srcArg || !dstArg) {
  console.error("Usage: node tools/postprocess.mjs <input> <output>");
  process.exit(1);
}
const SRC = srcArg;
const DST = dstArg;

/* ============================================================
 * ENUM SETS
 * ============================================================ */
const E = {
  subject_type: new Set(["person","garment","footwear","accessory","object","animal"]),
  category: new Set(["top","bottom","outerwear","dress","footwear","accessory","unknown"]),
  primary_category: new Set(["casual","smart_casual","business","formal","evening","athleisure","boho","minimalist","romantic","streetwear","vintage","preppy","punk","gothic","sporty","unknown"]),
  secondary_tags: new Set(["summer","winter","spring","autumn","transitional","feminine","masculine","androgynous","textured","smooth","layered","monochrome","high_contrast","colorful","neutral_palette","pastel","earthy","structured","flowy","fitted","oversized","handmade_look","polished","relaxed","edgy","romantic_detail"]),
  formality_level: new Set(["very_casual","casual","smart_casual","business_casual","business","formal","evening","unknown"]),
  occasion_fit: new Set(["brunch","garden_party","city_walk","date","office","beach","wedding_guest","festival","gym","lounge","dinner","club","travel","everyday","unknown"]),
  season: new Set(["spring","summer","autumn","winter","transitional","all_season","unknown"]),
  climate_hint: new Set(["hot","warm","mild","cool","cold","unknown"]),
  slots: new Set(["top","bottom","outerwear","footwear","accessory","bag"]),
  silhouette_shape: new Set(["hourglass","column","a_line","inverted_triangle","rectangle","trapezoid","unknown"]),
  principles_present: new Set(["high_waist_elongation","waist_emphasis","texture_contrast","color_blocking","monochrome_base","statement_piece","layered_volume","proportion_balance","exposed_skin_zone","horizontal_line_emphasis","vertical_line_emphasis","asymmetry","handmade_texture","neutral_base_statement_top","romantic_detail","structural_minimalism"]),
  silhouette_emphasis: new Set(["waist","chest","hips","shoulders","legs","back","neck","muscular_arms","muscular_shoulders","muscular_legs","muscular_back","broad_shoulders","defined_chest","defined_abs","defined_torso","defined_back","defined_glutes","full_bust","wide_hips","hourglass_waist","v_taper"]),
  exposed_zones: new Set(["shoulders","arms_upper","arms_full","chest_upper","chest_deep","midriff","back_upper","back_lower","waist","legs_upper","legs_full","neck","ankles","feet"]),
  covered_zones: new Set(["shoulders","arms_upper","arms_full","chest","torso","waist","hips","legs_upper","legs_full","neck","back"]),
  cut_coding: new Set(["scoop_neckline","v_neckline","halter","off_shoulder","sweetheart","wrap","peplum","fit_and_flare","crop_top","midi","maxi","a_line","empire_waist","smocked","ruched","crew_neck","collared","button_down","lapel","straight_cut","boxy","utility","cargo","oversized","shoulder_line","crew_tshirt","straight_jeans","sneakers","hoodie","joggers","open_front","zip_up"]),
  detail_coding: new Set(["ruffles","lace","ribbons","bows","embroidery","floral_pattern","delicate_jewelry","hoop_earrings","thin_straps","thick_straps","halter_straps","pearls","sequins","pastel_trim","openwork_knit","eyelet","smocking","smocked","pleats","layered_tiers","high_waistband","cropped_hem","deep_neckline","lapels","shoulder_pads","buckles","zippers","cargo_pockets","heavy_stitching","metal_hardware","utility_straps","patches","buttons","seams","pockets","high_heel","strappy","open_toe","distressed_denim","frayed_hem","faded_wash","raglan_sleeves","kangaroo_pocket","drawstring_hood","drawstring_waist","zip_closure","fly_visible"]),
  color_coding: new Set(["pastel","soft_palette","light_tones","dark_palette","monochrome_dark","earth_tones","neutral_palette","greyscale","high_chroma","neon","bright_primary","high_contrast"]),
  material_coding: new Set(["silk","chiffon","lace","tulle","cashmere","satin","velvet","leather","denim","canvas","corduroy","wool","tweed","nylon","cotton","jersey","linen","synthetic_blend","knit","crochet","straw","wood","metal"]),
  presentation_coding: new Set(["soft_pose","delicate_gesture","flowing_stance","curved_lines","structured_pose","grounded_stance","straight_lines","squared_shoulders","front_presentation","rear_presentation","side_presentation"]),
  build_coding: new Set(["muscular","athletic","defined_abs","defined_legs","lean","bulky","broad_shoulders","narrow_waist","wide_hips","hourglass","pear_shape","inverted_triangle","v_taper","full_bust","full_thighs","curvy","slim","petite","soft_build"]),
  relationship_type: new Set(["worn_by","attached_to","covers","reveals","hides","creates_volume","creates_line","changes_silhouette","matches_color_with","part_of_outfit"]),
  effect: new Set(["creates_volume","creates_line","defines_waist","exposes_skin","creates_contrast","echoes_environment","emphasizes_vertical","emphasizes_horizontal"]),
  camera_angle: new Set(["eye-level","high","low","unknown"]),
  orientation: new Set(["portrait","landscape","square"]),
  location_type: new Set(["indoor","outdoor","studio","unknown"]),
  fit: new Set(["fitted","relaxed","loose","oversized","bodycon","straight","unknown"]),
  color_analysis_temperature: new Set(["warm","cool","neutral"]),
  color_analysis_depth: new Set(["light","medium","dark"]),
  color_analysis_saturation: new Set(["muted","saturated","vivid"]),
  color_analysis_brightness: new Set(["soft","bright","deep"]),
  color_analysis_contrast_role: new Set(["base","accent","neutral","unknown"]),
  line_direction: new Set(["vertical","horizontal","diagonal","mixed"]),
  line_types: new Set(["straight","curved","broken","continuous","interrupted"]),
  line_weight: new Set(["thin","medium","thick"]),
  line_character: new Set(["soft","sharp","smooth","rigid","dynamic","calm","chaotic","rhythmic"]),
  line_curvature: new Set(["straight","c_curve","s_curve","u_curve","arc","wavy","zigzag","irregular"]),
  line_rhythm: new Set(["none","regular","irregular","alternating","dense","sparse"]),
  line_length: new Set(["short","medium","long","continuous","interrupted","mixed"]),
  line_source: new Set(["construction","contour","decorative","print"]),
  surface_smoothness: new Set(["smooth","textured","rough"]),
  surface_sheen: new Set(["matte","satin","glossy","metallic","wet"]),
  surface_transparency: new Set(["opaque","semi_sheer","sheer","transparent"]),
  surface_pile: new Set(["none","soft_pile","fur_like","napped"]),
  surface_reflectivity: new Set(["low","medium","high"]),
  movement_static_or_dynamic: new Set(["static","dynamic"]),
  movement_pattern: new Set(["follows_body","flows_independently","swings","drapes","resists"]),
  movement_speed: new Set(["slow","medium","fast"]),
  movement_amplitude: new Set(["small","medium","large"]),
  garment_body_effect_type: new Set(["reveals_area","hides_contour","creates_volume","emphasizes_line","changes_silhouette","defines_waist","adds_texture"]),
  style_visual_context_tags: new Set(["summer","winter","spring","autumn","print_mix","minimal","layered","monochrome","high_contrast","colorful","pastel","earthy","feminine","masculine","androgynous","casual_summer","street","romantic","sporty"]),
  pose_language: new Set(["fashion_pose","front_presentation","rear_presentation","side_presentation","waist_emphasis","contrapposto","relaxed_stance","symmetrical_stance","motion_pose","soft_pose","structured_pose"]),
  visibility_region: new Set(["head","face","hair","neck","shoulders","arms","hands","torso","chest","waist","abdomen","hips","legs","feet"]),
  design_details: new Set(["ruffles","buttons","seams","embroidery","cutwork","ribbing","smocking","frayed_hem","openwork_knit","eyelet","thin_straps","thick_straps","halter_straps","high_waistband","deep_neckline","v_neckline","scoop_neckline","layered_tiers","pleats","belt","pockets_visible","zipper_visible","fly_visible","lace_trim","cropped_hem","asymmetrical_hem","shoulder_pads","lapels","cargo_pockets","buckles","floral_pattern","botanical_print","distressed_denim","heavy_stitching","faded_wash","smocked","raglan_sleeves","kangaroo_pocket","drawstring_hood","drawstring_waist","zip_closure"]),
};

/* ============================================================
 * ZONES
 * ============================================================ */
const ZONE_PARENTS = {
  torso: ["chest", "abdomen", "back", "waist"],
  legs: ["legs_upper", "legs_lower"],
  arms: ["arms_upper", "arms_lower"],
};
const ZONE_ALIASES = {
  upper_arms: "arms_upper", lower_arms: "arms_lower", forearms: "arms_lower",
  upper_legs: "legs_upper", lower_legs: "legs_lower",
  calves: "legs_lower", knees: "legs_lower", thighs: "legs_upper",
  toes: "feet", upper_chest: "chest_upper",
  upper_back: "back_upper", lower_back: "back_lower",
  arm_full: "arms_full", leg_full: "legs_full",
};

/* ============================================================
 * CUT_ENUM_ALIASES — v3.8: возвращены потерянные + новые
 * ============================================================ */
const CUT_ENUM_ALIASES = {
  crew_neckline: "crew_neck", round_neckline: "crew_neck", round_neck: "crew_neck",
  v_neck: "v_neckline", deep_v_neckline: "v_neckline", deep_v_neck: "v_neckline",
  crew_tshirt: "crew_tshirt",
  smocked_waist: "smocked", smocked_waistband: "smocked",
  open_cardigan: "open_front",
  a_line_skirt: "a_line", a_line_dress: "a_line",
  fitted: "straight_cut",
  mini_skirt: "midi", mini_length: "midi", midi_skirt: "midi", midi_length: "midi",
  maxi_dress: "maxi", maxi_length: "maxi",
  straight_leg: "straight_cut", wide_leg: "straight_cut", flared_jeans: "straight_jeans",
  cargo_shorts: "cargo", cargo_shorts_cut: "cargo", cargo_pants: "cargo",
  high_waist_shorts: "straight_cut", high_waist_short: "straight_cut",
  shorts: "straight_cut", pants: "straight_cut", jeans: "straight_jeans",
  long_sleeve: "straight_cut", long_sleeves: "straight_cut",
  short_sleeve: "straight_cut", short_sleeves: "straight_cut",
  cap_sleeves: "straight_cut", puff_sleeves: "straight_cut",
  sleeveless: "straight_cut", knee_length: "midi",
  mid_thigh_length: "midi", mid_thigh: "midi",
  short_length: "midi", short_hem: "midi",
  smocked: "smocked", ruched: "ruched",
  halter: "halter", tank_straps: "straight_cut",
  sweetheart_neckline: "sweetheart", off_the_shoulder: "off_shoulder",
  square_neckline: "scoop_neckline",
  halter_neck: "halter", halter_tie_neck: "halter",
  cropped_knit: "crop_top", cropped_shirt: "crop_top",
  fitted_jeans: "straight_jeans", ankle_cropped_jeans: "straight_jeans",
  high_waist_midi_skirt: "midi",
  mid_thigh_shorts_line: "midi", mid_thigh_short_line: "midi",
  above_knee_length: "midi", above_knee_hem: "midi", high_waist_mini: "midi",
  full_length_legs: "maxi", ankle_length_skirt: "maxi",
  ankle_length: "midi", ankle_crop: "midi",
  racerback: "straight_cut", notched_lapel: "lapel",
  drop_shoulders: "oversized", open_back: "open_front",
  high_waist_wide_leg_pants: "straight_cut",
  high_waist_leggings: "straight_cut",
  mid_waist_shorts: "straight_cut",
  drawstring_waist_joggers: "joggers", elastic_cuffs: "joggers",
  puffed_short_sleeves: "straight_cut", fitted_tank: "straight_cut",
  ruffled_hem: "a_line", ribbed_cuffs_hem: "straight_cut",
  strapless_corset_body: "off_shoulder", wide_straps: "straight_cut",
  scalloped_top_edge: "scoop_neckline", round_neck_with_v_cut: "v_neckline",
  cropped_at_waist: "crop_top", relaxed_pants: "straight_cut",
  high_neck: "crew_neck", low_top_sneaker: "sneakers",
  off_shoulder_ruffle: "off_shoulder", cinched_waist: "straight_cut",
  crop_length: "crop_top", straight_neckline: "scoop_neckline",
  flared_leg: "straight_cut", cropped: "crop_top",
  thin_tank_straps: "straight_cut", back_visible: "open_front",
  one_shoulder: "off_shoulder", flared_hem: "a_line",
  mid_thigh_hem: "midi", bralette_cut: "crop_top",
  high_neckline: "crew_neck", cropped_trousers: "crop_top",
  fitted_skirt: "straight_cut", knee_high_socks: "straight_cut",
  hood: "hoodie", elastic_band_under_bust: "straight_cut",
  elasticated_waist: "straight_cut",
  open_front: "open_front", mid_waist: "straight_cut",
  zipper_fly: "fly_visible", belt_loops: "seams",
  front_tie: "drawstring_waist", a_line_flare: "a_line",
  button_fly: "fly_visible", square_neck: "scoop_neckline",
  short_strap: "thin_straps", gathered_top: "ruched",
  thick_platform_sole: "high_heel", low_top: "sneakers",
  gathered_cuffs: "ruched", woven_body: "cotton",
  strap_attached: "thin_straps", patches: "patches",
  button: "buttons", beaded: "delicate_jewelry",
  wide_waistband: "high_waistband", mandarin_collar: "collared",
  keyhole_back: "open_front", tiered: "layered_tiers",
  sheath_dress: "straight_cut", long_cardigan: "open_front",
  cropped_cardigan: "crop_top", distressed_detail: "distressed_denim",
  full_length: "maxi", floor_length: "maxi",
  loose_dress: "straight_cut", straight_trousers: "straight_cut",
  fitted_bodice: "straight_cut",
  high_waisted_shorts: "straight_cut",
  high_waisted_pants: "straight_cut",
  ruffle_trim: "ruffles", tie_back: "drawstring_waist",
  cuffed_hem: "straight_cut", cuffed_ankles: "straight_cut",
  thick_sole: "high_heel", heeled_sandal: "high_heel",
  low_top_sneakers: "sneakers", mid_thigh_shorts: "midi",
  mid_calf_length: "midi", short_shorts: "midi",
  button_down_front: "button_down", stand_collar: "collared",
  cowl_neckline: "scoop_neckline", fitted_top: "straight_cut",
  high_rise_shorts: "straight_cut", bib_overall: "straight_cut",
  sleeveless_bib: "straight_cut", straight_hem: "straight_cut",
  ankle_length_jeans: "straight_jeans", snug_fit: "fitted",
  tiered_skirt: "a_line", ruffled_shoulders: "straight_cut",
  relaxed_fit: "straight_cut", loose_fit: "straight_cut",
  strapless: "off_shoulder", drawstring: "drawstring_waist",
  ribbed_cuffs: "straight_cut",
  cropped_cut: "crop_top",
  underbust_band: "straight_cut",
  cropped_tank: "crop_top",
  turtleneck: "crew_neck",
  crisscross_straps: "straight_cut",
  high_cut_leg: "straight_cut",
  two_piece: "straight_cut",
  fitted_pants: "straight_cut",
  v_waistband: "straight_cut",
  chunky_sole: "high_heel",
  flat_sandals: "straight_cut",
  camisole: "straight_cut",
  // === v3.7 ===
  high_waist_jeans: "straight_jeans",
  high_waisted_jeans: "straight_jeans",
  high_rise_jeans: "straight_jeans",
  bell_sleeves: "straight_cut",
  corset_top: "straight_cut",
  romper_shorts: "crop_top",
  oversized_sweater: "oversized",
  color_blocked: "straight_cut",
  color_block: "straight_cut",
  relaxed_top: "straight_cut",
  // === v3.8 — ВОЗВРАТЫ + новые ===
  front_zipper: "zip_up",
  pencil_silhouette: "straight_cut",
  wide_flare: "a_line",
  low_cut_frame: "straight_cut",
  cuffed_ankle: "straight_cut",
  sleeveless_or_short_top: "straight_cut",
  loose_leg: "straight_cut",
  flat_sandal: "straight_cut",
  cropped_jeans: "straight_jeans",
  ribbed_hem: "straight_cut",
  slim_leg: "straight_cut",
  sleeveless_tank: "straight_cut",
  shift_cut: "straight_cut",
  sheath_cut: "straight_cut",
  crew_neck: "crew_neck",
  puffed_sleeves: "straight_cut",
  fitted_body: "straight_cut",
  bell_cuffs: "straight_cut",
  long_length: "maxi",
  flat_waistband: "high_waistband",
  narrow_waistband: "high_waistband",
  halter_ties: "halter",
  diagonal_cutout: "open_front",
  strapless_straight_neckline: "off_shoulder",
  wide_brim_hat: "straight_cut",
};

/* ============================================================
 * CUT_TO_DETAIL
 * ============================================================ */
const CUT_TO_DETAIL = {
  high_waisted:"high_waistband", high_waist:"high_waistband", high_rise:"high_waistband",
  high_waistband:"high_waistband", mid_rise:"high_waistband",
  cropped_hem:"cropped_hem", cropped_length:"cropped_hem", cropped_top:"crop_top",
  deep_neckline:"deep_neckline",
  thin_straps:"thin_straps", thick_straps:"thick_straps",
  halter_straps:"halter_straps", spaghetti_straps:"thin_straps",
  tank_straps:"thin_straps", shoulder_straps:"thin_straps",
  thin_adjustable_straps:"thin_straps", thin_halter_straps:"halter_straps",
  frayed_hem:"frayed_hem", raw_hem:"frayed_hem", raw_cut_hem:"frayed_hem",
  raw_edge_hem:"frayed_hem", raw_frayed_hem:"frayed_hem", raw_unfinished_edge:"frayed_hem",
  high_low_hem:"asymmetrical_hem", uneven_hem:"asymmetrical_hem",
  asymmetrical_hem:"asymmetrical_hem", short_hem:"cropped_hem",
  heavy_stitching:"heavy_stitching", buttons:"buttons", pockets:"pockets",
  faded_wash:"faded_wash", distressed_denim:"distressed_denim", smocked:"smocked",
  elasticized_waist:"drawstring_waist", elastic_waist:"drawstring_waist",
  elastic_waistband:"drawstring_waist",
  waist_tie:"drawstring_waist", tied_waist:"drawstring_waist",
  tie_belt:"drawstring_waist", tied_front:"drawstring_waist", tie_front:"drawstring_waist",
  pointed_collar:"collared", button_up_shirt:"button_down", button_up:"button_down",
  zip_fly:"fly_visible", front_fly:"fly_visible",
  waistband_button:"buttons", button_front:"buttons", button_placket:"buttons", button_closure:"buttons",
  flap_pockets:"pockets", patch_pockets:"pockets", front_pockets:"pockets",
  back_pockets:"pockets", back_patch_pockets:"pockets", side_pockets:"pockets",
  cargo_side_pockets:"cargo_pockets",
  zippers:"zippers", zip_closure:"zip_closure", exposed_zipper:"zippers",
  lace_up_front:"zippers", lace_up_back:"zippers", lace_up:"zippers",
  metal_hardware:"metal_hardware",
  open_toe:"open_toe", closed_toe:"open_toe", strappy:"strappy",
  high_heel:"high_heel", platform:"high_heel", flat_sole:"strappy",
  statement_size:"cropped_hem",
  ankle_strap:"thin_straps", ankle_straps:"thin_straps",
  platform_sole:"high_heel", chunky_sole:"high_heel", thick_sole:"high_heel",
  handheld_strap:"thin_straps", strap:"thin_straps",
  tie_front_knot:"drawstring_waist",
  slit: "asymmetrical_hem",
  wide_waistband: "high_waistband",
  ruffle_trim: "ruffles",
  distressed_detail: "distressed_denim",
  distressed_details: "distressed_denim",
  tie_back: "drawstring_waist",
  tied_hem: "drawstring_waist",
  tie_waist: "drawstring_waist",
  tiered: "layered_tiers",
  belt_loops: "seams",
  strappy_heels: "high_heel",
  heeled_sandal: "high_heel",
  cropped_loose_hem: "cropped_hem",
  slightly_cropped_hem: "cropped_hem",
  pleated_skirt: "pleats",
  scalloped_hem: "asymmetrical_hem",
  buckle_straps: "buckles",
  drawstring: "drawstring_waist",
  bell_sleeves: "straight_cut",
  vertical_stripes: "floral_pattern",
  high_waist_jeans: "high_waistband",
  high_waisted_jeans: "high_waistband",
  high_rise_jeans: "high_waistband",
  flare: "a_line",
  pull_on: "straight_cut",
  wide_hem: "straight_cut",
  snug_fit: "fitted",
  corset_top: "straight_cut",
  romper_shorts: "crop_top",
  oversized_sweater: "oversized",
  color_blocked: "straight_cut",
  color_block: "straight_cut",
  relaxed_top: "straight_cut",
};

/* ============================================================
 * DETAIL_ALIASES — v3.8
 * ============================================================ */
const DETAIL_ALIASES = {
  gathered_waist:"drawstring_waist", gathered_elastic_waist:"drawstring_waist",
  gathered_waistband:"drawstring_waist", smocked_waistband:"smocked",
  ruffled_hem:"ruffles", ruffled_sleeves:"ruffles", ruffled_shoulders:"ruffles",
  ruffle_neckline_trim:"ruffles", tiered_ruffles:"layered_tiers",
  fair_isle_pattern:"embroidery", damask_print:"floral_pattern",
  geometric_print:"floral_pattern", geometric_floral_print:"floral_pattern",
  polka_dot:"floral_pattern", polka_dot_print:"floral_pattern",
  checkerboard_pattern:"floral_pattern", floral_print:"floral_pattern",
  botanical_print:"floral_pattern", small_floral_print:"floral_pattern",
  heart_motifs:"floral_pattern", multicolor_stripes:"floral_pattern",
  horizontal_stripes:"floral_pattern", vertical_stripes:"floral_pattern",
  layered_necklaces:"delicate_jewelry", layered_necklace:"delicate_jewelry",
  layered_chains:"delicate_jewelry", layered_chain:"delicate_jewelry",
  beaded_bracelets:"delicate_jewelry", beaded_necklace:"delicate_jewelry",
  beaded_strand:"delicate_jewelry", beaded_texture:"delicate_jewelry",
  stacked_bracelets:"delicate_jewelry", stacked_bangles:"delicate_jewelry",
  stacked_bands:"delicate_jewelry", gold_jewelry:"delicate_jewelry",
  delicate_gold_jewelry:"delicate_jewelry", layered_bracelets:"delicate_jewelry",
  gold_bracelet:"delicate_jewelry", gold_chain:"delicate_jewelry",
  gold_rings:"delicate_jewelry", gold_band:"delicate_jewelry",
  gold_bangle:"delicate_jewelry", silver_chain:"delicate_jewelry",
  silver_bracelet:"delicate_jewelry", silver_band:"delicate_jewelry",
  chain_strap:"delicate_jewelry", chain:"delicate_jewelry", chain_links:"delicate_jewelry",
  large_hoops:"hoop_earrings", small_hoops:"hoop_earrings",
  hoop_shape:"hoop_earrings", hoop_form:"hoop_earrings",
  pendant:"delicate_jewelry", pendant_drop:"delicate_jewelry",
  pendant_drops:"delicate_jewelry", single_necklace:"delicate_jewelry",
  necklace:"delicate_jewelry", ring:"delicate_jewelry", ring_band:"delicate_jewelry",
  rings:"delicate_jewelry", bracelet:"delicate_jewelry",
  watch_design:"delicate_jewelry", watch:"delicate_jewelry",
  statement_earrings:"hoop_earrings", fringe_bag:"delicate_jewelry",
  woven_texture:"lace_trim",
  open_knit:"openwork_knit", open_work:"openwork_knit",
  ribbed_knit:"ribbing", ribbed_cuffs:"ribbing", cable_knit:"ribbing",
  corset_seams:"seams", definition_seams:"seams", vertical_seams:"seams",
  dart_seams:"seams", topstitching:"seams", double_stitching:"seams",
  minimal_seaming:"seams",
  pockets_visible:"pockets", cargo_side_pockets:"cargo_pockets",
  exposed_zipper:"zippers", zip_fly:"fly_visible",
  scalloped_hem:"asymmetrical_hem", high_low_hem:"asymmetrical_hem",
  asymmetrical_hem:"asymmetrical_hem", uneven_hem_line:"asymmetrical_hem",
  printed_dress:"floral_pattern",
  bow_detail:"bows", ribbon_trim:"ribbons",
  lace_detail:"lace", lace_edges:"lace",
  pearl_buttons:"pearls", sequin_trim:"sequins",
  eyelet_trim:"eyelet", crochet_trim:"openwork_knit",
  gold_button:"buttons", gold_buckle:"buckles", statement_button:"buttons",
  patch:"patches", quilted:"seams",
  pleated_skirt:"pleats", pleated_front:"pleats",
  ruched_waist:"ruched", ruched_bodice:"ruched", smocked_panel:"smocking",
  built_in_shorts:"pockets", layered_tee:"layered_tiers",
  ribbed_hem:"ribbing",
  tie_waist:"drawstring_waist", back_tie:"drawstring_waist",
  puffed_sleeves_with_elasticized_hems:"ruffles",
  raw_rolled_top_hem:"frayed_hem", frayed_denim_hem:"frayed_hem",
  thin_halter_strap:"halter_straps",
  horizontal_multicolor_stripes:"floral_pattern",
  ankle_bangles:"delicate_jewelry", earrings:"delicate_jewelry",
  tweed_like_texture:"ribbing",
  white_laces:"zippers", gold_buckle_belt:"buckles",
  center_front_zipper:"zippers", belt_loops_no_belt:"seams",
  visible_topstitching:"seams", boning:"seams",
  plaid_pattern:"floral_pattern", colorblock_panels:"floral_pattern",
  line_art_print:"floral_pattern",
  ruffled_shoulder_edges:"ruffles",
  ruffle_short_sleeves:"ruffles",
  ruffled_standing_collar:"ruffles",
  side_gathers:"ruched",
  rear_pockets_with_black_stitching:"pockets",
  back_pocket_topstitching:"pockets",
  ribbed_texture:"ribbing",
  chunky_platform_soles:"high_heel",
  dangle_earrings:"delicate_jewelry",
  bracelet_and_ring:"delicate_jewelry",
  gold_pendant:"delicate_jewelry", gold_watch:"delicate_jewelry",
  gold_waistband_button:"buttons",
  chain_bracelet:"delicate_jewelry", thin_bracelet:"delicate_jewelry",
  dangling_earrings:"hoop_earrings",
  panel_seaming:"seams", curved_hem:"asymmetrical_hem",
  ruched_waistband:"ruched",
  chunky_sneakers:"high_heel", chunky_shape:"high_heel",
  rips:"distressed_denim", crochet_openwork:"openwork_knit",
  floral_lace:"lace", buckle_hardware:"buckles",
  front_knot:"drawstring_waist", side_cargo_pockets:"cargo_pockets",
  ankle_cuffs:"straight_cut", white_side_stripes:"floral_pattern",
  tied_hem:"drawstring_waist",
  structured_clutch:"pockets", canvas_sneakers:"seams",
  fine_chain:"delicate_jewelry", long_chain:"delicate_jewelry",
  gold_bands:"delicate_jewelry", hoops:"hoop_earrings",
  brown_bracelet:"delicate_jewelry", delicate_jewelry:"delicate_jewelry",
  whiskering:"faded_wash", wide_armholes:"straight_cut",
  self_belt_tie:"drawstring_waist",
  prints: "floral_pattern", ties: "drawstring_waist",
  distressed_details: "distressed_denim",
  polka_dots: "floral_pattern", abstract_print: "floral_pattern",
  animal_print: "floral_pattern", lace_details: "lace",
  ruffle_hem: "ruffles", ruffled_tiers: "layered_tiers",
  front_tie: "drawstring_waist", front_slit: "asymmetrical_hem",
  keyhole_opening: "open_front", open_front: "open_front",
  zip_pockets: "zippers", gingham_check: "floral_pattern",
  corduroy_wales: "ribbing", chunky_yarn: "ribbing",
  stacked_accessories: null, belt_over_top: null, structured_bag: null,
  black_on_black_stitching: "heavy_stitching", smocked_back: "smocking",
  lace_up_boots: "zippers", gold_hardware: "metal_hardware",
  stud_form: "metal_hardware", toe_strap: "strappy",
  slip_on: "strappy", strappy_design: "strappy",
  tassel_drop: "delicate_jewelry", cuffed_hem: "frayed_hem",
  cuffed_hems: "frayed_hem",
  matte_shell: null, glossy_shell: null, top_handle: null,
  no_logos: null, flat_lay_placement: null, defined_waist: null,
  fitted_silhouette: null, a_line_silhouette: null, slim_fit: null,
  snug_fit: null, relaxed_fit: null, loose_fit: null,
  round_neckline: "seams", ruffles: "ruffles", puff_sleeves: "ruffles",
  ruffle_sleeves: "ruffles", underbust_band: "seams",
  crisscross_back: "thin_straps", chain_necklace: "delicate_jewelry",
  text_print: "floral_pattern", rainbow_stripes: "floral_pattern",
  pastel_stripes: "floral_pattern", v_shaped_waistband: "high_waistband",
  side_slash_pockets: "pockets", defined_waist_seams: "seams",
  fitted_bodice: "straight_cut", large_silver_buckle: "buckles",
  metallic_heels: "high_heel", open_toe_heels: "open_toe",
  thigh_rips: "distressed_denim", flap_back_pockets: "pockets",
  slip_on_sneakers: "zippers", color_accented_sneakers: "strappy",
  chain_strap_bag: "delicate_jewelry", ankle_wrap_sandals: "strappy",
  cuffed_ankles: "frayed_hem", gold_bracelets: "delicate_jewelry",
  wide_brim_hat: null, gathering: "ruched",
  gathered_skirt: "ruched", gathered_fabric: "ruched",
  raglan_seams: "seams", back_yoke: "seams",
  button_waistband: "buttons", side_zipper: "zippers",
  buckle_closure: "buckles", bold_red: null, plain_black: null,
  no_fading: null, no_laces: null, stacked: null, longline: null,
  raw_edges: "frayed_hem", beads: "pearls",
  thin_links: "delicate_jewelry", handheld_form: null,
  wrist_band: "delicate_jewelry", mid_heel: "high_heel",
  round_toe: "open_toe", mid_calf_shaft: null, short_handle: null,
  long_thin_chain: "delicate_jewelry", pooling_hem: "straight_cut",
  straight_back_neckline: "straight_cut",
  // === v3.8 new ===
  ribbing: "seams",
  low_heel: "high_heel",
  wide_brim: null,
  rounded_crown: null,
  round_shape: null,
  belt: "buckles",
  // drops
  high_bun: null, long_hair: null, long_wavy_hair: null,
  middle_parted_blonde_hair: null, blonde_shoulder_length_hair_edge: null,
  long_loose_hair: null, long_nails: null, body_hugging_fit: null,
  snug_fit_shirt: null, cinched_waist_blazer: null,
  seamless_look_leggings: null, sports_bra_cut: null,
  pastel_pink_top: null, glossy_leather_look: null,
  white_nails: null, hand_on_head: null, hands_on_hips: null,
  bright_pink_bag: null, white_hood_interior: null,
  long_wavy_blonde_hair: null, loose_wavy_hair: null,
  simple_unadorned_design: null,
  white_underlayer_at_neckline_and_back: null,
  diamond_leaf_motif: null, hands_on_hips_pose: null,
  glossy_leather_texture: null, metallic_shimmer: null,
  stacked_flat_lay: null, blonde_hair: null,
  blue_door_backdrop: null,
};

/* ============================================================
 * COLOR_EXACT / MATERIAL_EXACT
 * ============================================================ */
const COLOR_EXACT = {
  white:"neutral_palette", white_top:"neutral_palette", white_solid:"neutral_palette",
  white_tone:"neutral_palette", black:"dark_palette", black_top:"dark_palette",
  black_denim:"dark_palette", solid_black:"dark_palette",
  all_black_activewear:"dark_palette", all_black:"dark_palette",
  earthy:"earth_tones", colorful:"high_chroma", neutral_tones:"neutral_palette",
  neutral:"neutral_palette", modern:"neutral_palette",
  pastel_pink:"pastel", pastel_pink_bottom:"pastel", pastel_stripes:"pastel",
  bright_pink:"bright_primary", bright_red:"bright_primary",
  denim_blue:"neutral_palette", medium_blue_denim:"neutral_palette",
  mid_wash_denim:"neutral_palette", light_blue_denim:"neutral_palette",
  medium_dark_blue_denim:"neutral_palette",
  light_gray:"neutral_palette", beige_neutral:"neutral_palette",
  brown_beige_neutrals:"earth_tones",
  light_green_print:"pastel", beige_ground_print:"earth_tones",
  gold_hardware:"bright_primary", metallic_accent:"bright_primary", red_accent:"bright_primary",
  multicolor_stripes:"high_chroma", pastel_multicolor:"pastel",
  navy_white_gold_stripes:"high_contrast", light_blue_white_stripes:"pastel",
  monochrome:"neutral_palette", monochrome_base:"neutral_palette",
  monochrome_dark:"dark_palette",
  warm:"earth_tones", cool:"neutral_palette",
  warm_tones:"earth_tones", cool_tones:"neutral_palette",
  pastel_palette:"pastel", high_contrast:"high_contrast", blue_white:"high_contrast",
  blue:"neutral_palette", red:"bright_primary", green:"earth_tones",
  yellow:"bright_primary", pink:"pastel", purple:"bright_primary",
  orange:"bright_primary", brown:"earth_tones", beige:"neutral_palette",
  gray:"neutral_palette", grey:"neutral_palette", cream:"neutral_palette",
  navy:"dark_palette", tan:"neutral_palette", coral:"bright_primary",
  gold:"bright_primary", silver:"greyscale",
  gold_accent:"bright_primary", gingham_contrast:"high_contrast",
  tonal_layering:"soft_palette", color_blocking:"high_contrast",
  plain_white:"neutral_palette",
  light_blue_wash:"light_tones",
  medium_blue_wash:"neutral_palette",
  deep_red:"dark_palette",
};
const MATERIAL_EXACT = {
  woven:"cotton", woven_shirt_fabric:"cotton", woven_plaid:"cotton",
  rigid_denim:"denim", denim:"denim", worn_denim:"denim", washed_denim:"denim",
  suede:"leather", leather:"leather", leather_like:"leather",
  leather_like_belt_and_bag:"leather",
  stretch_knit_top:"knit", stretch_performance_knit:"knit",
  stretch_knit:"knit", ribbed_knit:"knit", cotton_knit:"knit",
  soft_knit:"knit", soft_stretchy_knit:"knit", soft_wool_like_knit:"knit",
  structured_wool_like:"wool", wool:"wool", wool_blend:"wool",
  chiffon_like_skirt:"chiffon", flowy_chiffon_or_satin_like_skirt:"chiffon",
  flowy_lightweight_fabric:"chiffon", flowing_trouser_fabric:"chiffon",
  satin:"satin", silk:"silk", rayon:"silk", viscose:"silk",
  stretch_jersey_like_tank:"jersey", jersey:"jersey",
  jersey_or_spandex_blend_stretch:"jersey",
  cotton_or_linen_like_top:"cotton", cotton:"cotton", light_woven:"cotton",
  linen:"linen", linen_like:"linen",
  crochet:"crochet", crochet_yarn:"crochet",
  straw:"straw", woven_straw:"straw", natural_straw:"straw",
  metal:"metal", gold:"metal", silver:"metal",
  canvas:"canvas", leather_like_sheen:"leather",
  smooth_synthetic_upper:"synthetic_blend",
  soft_shiny_jogger_fabric:"synthetic_blend",
  soft_knit_fleece_like:"knit",
  smooth_stretch:"synthetic_blend", smooth_black_fabric:"synthetic_blend",
  stretch_shirt:"cotton", lightweight_drapey_woven:"cotton",
  rubber:"synthetic_blend",
  gold_metal:"metal", silver_metal:"metal",
  knit_jersey:"jersey", white_canvas:"canvas",
};

/* ============================================================
 * PRESENTATION_ALIASES / RELATIONSHIP_ALIASES / EFFECT_ALIASES
 * / SLOT_ALIASES / OCCASION_ALIASES / TAG_ALIASES
 * ============================================================ */
const PRESENTATION_ALIASES = {
  rear_view_presentation:"rear_presentation", rear_facing_presentation:"rear_presentation",
  rear_three_quarter_presentation:"rear_presentation", rear_facing:"rear_presentation",
  rear_close_up_crop:"rear_presentation", rear_partial_view:"rear_presentation",
  waist_down_crop:"rear_presentation",
  front_facing_presentation:"front_presentation", front_view_presentation:"front_presentation",
  front_facing:"front_presentation", front_partial_view:"front_presentation",
  three_quarter_front:"front_presentation", three_quarter_presentation:"front_presentation",
  side_profile_presentation:"side_presentation",
  side_three_quarter_presentation:"side_presentation",
  waist_focus:"structured_pose", confident_stance:"structured_pose",
  hand_on_hip_pose:"structured_pose", hand_on_hip:"structured_pose",
  hand_in_pocket:"structured_pose", bag_in_hand:"structured_pose",
  walking_pose:"structured_pose", walking_presentation:"structured_pose",
  athletic_stance:"structured_pose", static_stance:"structured_pose",
  hands_on_hips:"structured_pose",
  hand_raised:"delicate_gesture", hand_to_neck:"delicate_gesture",
  hand_on_hat:"delicate_gesture", soft_gesture:"delicate_gesture",
  hair_gesture:"delicate_gesture",
  fashion_editorial:"fashion_pose",
  casual_hands_in_pockets:"relaxed_stance",
  casual_stance:"relaxed_stance",
  neutral_stance:"straight_lines", symmetrical_stance:"straight_lines",
  seated_pose:"soft_pose", seated_picnic_pose:"soft_pose",
  legs_crossed:"soft_pose", legs_crossed_to_side:"soft_pose",
  clutch_in_hand:"delicate_gesture", arm_extended_with_bag:"delicate_gesture",
  hand_with_bag:"delicate_gesture", prop_interaction:"delicate_gesture",
  hand_on_head_pose:"delicate_gesture",
  weight_shifted_stance:"relaxed_stance", hands_in_pockets:"relaxed_stance",
  waist_up_close_up:"front_presentation", mid_body_close_up:"front_presentation",
  waist_crop:"front_presentation", front_detail_crop:"front_presentation",
  studio_detail_crop:"front_presentation",
  mid_body_crop_presentation:"front_presentation",
  cropped_presentation:"front_presentation",
  seated_presentation:"soft_pose",
  relaxed_pose:"relaxed_stance",
};
const RELATIONSHIP_ALIASES = {
  held_by:"attached_to", carried_by:"attached_to",
  displayed_with:"part_of_outfit", layered_under:"part_of_outfit",
  part_of_set:"part_of_outfit", meets_hem_with:"covers",
  overlaps:"part_of_outfit", fills_exposed_zone:"covers",
  creates_contrast_with:"matches_color_with",
  matches_material_with:"matches_color_with",
  matches_texture_with:"matches_color_with", matches_style_with:"part_of_outfit",
  contrasts_color_with:"matches_color_with", contrasts_texture:"matches_color_with",
  defines_waist:"part_of_outfit", defines_waist_on:"part_of_outfit",
  creates_contrast:"matches_color_with",
  interacted_with:"part_of_outfit", interacts_with:"part_of_outfit",
  stacked_on:"part_of_outfit", maps_contour_of:"part_of_outfit",
  seated_on:"attached_to", same_design:"matches_color_with",
};
const EFFECT_ALIASES = {
  softens_contour:"creates_volume", adds_height:"emphasizes_vertical",
  creates_focus:"creates_contrast", emphasizes_width:"emphasizes_horizontal",
  creates_texture:"creates_line",
  elongates_line:"emphasizes_vertical", elongates_legs:"emphasizes_vertical",
  elongates_figure:"emphasizes_vertical",
  adds_volume:"creates_volume", adds_color_accent:"creates_contrast",
  background_contrast:"creates_contrast", sheer_contrast:"creates_contrast",
  uneven_hem_line:"emphasizes_horizontal", reveals_area:"exposes_skin",
  hides_contour:"creates_volume", adds_texture:"creates_line",
  follows_contour:"creates_line", creates_highlight:"creates_line",
  frames_area:"creates_contrast", adds_movement:"creates_line",
  displays_product:"creates_line", fabric_movement:"creates_line",
  draws_focus:"creates_contrast", layering_sheer:"creates_volume",
  print_focus:"creates_contrast", hem_detail:"creates_line",
  minimal_silhouette:"emphasizes_vertical", texture_focus:"creates_line",
  detail_accent:"creates_line", adds_detail_accent:"creates_line",
  warm_palette_harmony:"creates_contrast", tonal_dressing:"creates_contrast",
  "adds_texture→creates_contrast":"creates_contrast",
  shows_variation:"creates_contrast",
};
const SLOT_ALIASES = {
  jewelry:"accessory", jewellery:"accessory",
  belt:"accessory", hat:"accessory", cap:"accessory", watch:"accessory",
  dress:"top", romper:"top", jumpsuit:"top", one_piece:"top",
  top_partial:"top", top_item_only:"top", top_layer:"top",
  top_under_blazer:"top", underlayer_top:"top", underlayer:"top",
  bottom_item_only:"bottom", bottom_partial:"bottom",
  outerwear_item_only:"outerwear", outerwear_partial:"outerwear",
  socks:"footwear", shoe:"footwear", shoes:"footwear",
};
const OCCASION_ALIASES = {
  leisure:"everyday", outing:"city_walk", vacation:"travel",
  shopping:"everyday", coffee_run:"everyday", market_visit:"everyday",
  autumn_walk:"city_walk", beach_day:"beach", casual_outing:"city_walk",
  outdoor_gathering:"festival", day_party:"festival", night_out:"dinner",
  date_night:"date", work_from_home:"lounge", street_style:"city_walk",
  concert:"festival", errands:"everyday", gym_session:"gym",
  city_outing:"city_walk", summer_outing:"everyday",
  spring_outing:"everyday", summer_event:"festival",
  summer_day_out:"everyday", day_out:"everyday", home:"lounge",
  evening_casual:"dinner", dinner_casual:"dinner", going_out:"dinner",
  errand:"everyday", casual_errand:"everyday",
  beach_outing:"beach", summer_day:"everyday", summer_leisure:"everyday",
  porch_or_home_portrait:"lounge", picnic:"everyday",
  workout:"gym", athleisure_outing:"gym", lounging:"lounge",
  everyday_casual:"everyday", office_casual:"office",
  lounge_chic:"lounge", evening_event:"dinner", summer_occasion:"festival",
  cocktail_hour:"dinner", vacation_dinner:"dinner", resort_evening:"dinner",
  beach_walk:"beach", resort:"travel",
  everyday_errand:"everyday", market_walk:"everyday",
  autumn_spring_day:"everyday", cafe:"everyday", weekend:"everyday",
  casual_event:"everyday", day_outing:"everyday",
  autumn_outing:"everyday", event_casual:"festival",
  statement_day:"everyday", art_event:"festival", home_outing:"everyday",
  party:"festival", pool:"beach", cocktail:"dinner", sport:"gym",
};
const TAG_ALIASES = {
  bohemian:"romantic", casual:"street", elegant:"romantic",
  sporty_chic:"sporty", bold:"high_contrast", classic:"minimal",
  neutral:"minimal", modern:"minimal", minimalist:"minimal",
  summery:"summer", spring_like:"spring", autumnal:"autumn",
  smart_casual:"polished", elegant_casual:"polished",
  coquette_casual:"romantic", chic:"polished", basic:"minimal",
  beach:"summer", resort:"summer", floral:"romantic",
  summer_boho:"romantic", soft_feminine:"feminine",
  beach_casual:"summer", casual_rock:"street",
  picnic_pastoral:"romantic", graphic_tank:"street",
  floral_midi:"romantic", athleisure:"sporty",
  boho:"romantic", streetwear:"street", urban:"street",
  casual_chic:"polished",
  // v3.8 — возврат рабочих
  graphic: "street",
  handmade: "handmade_look",
  // drops
  retro: null, knit: null, textured: null, polished: null,
  cozy: null, effortless: null, cozy_chic: null, crochet: null,
  product_style: null, product_shot: null, product_view: null,
  product_display: null, edgy: null,
};

/* ============================================================
 * IMPRESSION_MAP + routeImpression
 * ============================================================ */
const IMPRESSION_MAP = {
  minimal_design: "minimal", clean_design: "clean", simple_design: "simple",
  simple_unadorned_design: "unadorned", structured_body: "structured",
  structured_design: "structured", compact_form: "compact",
  compact_design: "compact", elegant_design: "elegant",
  sporty_design: "sporty", classic_design: "classic",
  modern_design: "modern", minimal_style: "minimal",
  clean_look: "clean", minimal_look: "minimal",
  shiny_finish: "shiny", metallic_finish: "metallic", glossy_finish: "glossy",
};

function routeImpression(v, garment) {
  if (!v) return false;
  const lo = lower(v);
  const word = IMPRESSION_MAP[lo];
  if (!word) return false;

  let target = null;
  if (garment?.visual_strategy?.style_role) target = garment.visual_strategy.style_role;
  else if (garment?.visual_strategy) {
    garment.visual_strategy.style_role = { visual_character: "" };
    target = garment.visual_strategy.style_role;
  } else {
    garment.visual_strategy = { style_role: { visual_character: "" } };
    target = garment.visual_strategy.style_role;
  }

  const current = target.visual_character || "";
  if (!current.includes(word)) {
    target.visual_character = current ? `${current} ${word}` : word;
  }
  return true;
}

/* ============================================================
 * DETAIL_TO_LINE + enrichLineAnalysis
 * ============================================================ */
const DETAIL_TO_LINE = {
  pleats:            { direction:"vertical",   rhythm:"regular",   source:"construction", curvature:["straight"] },
  ribbing:           { direction:"vertical",   rhythm:"regular",   source:"construction", curvature:["straight"] },
  seams:             { direction:"mixed",      source:"construction" },
  darts:             { direction:"diagonal",   source:"construction" },
  zippers:           { direction:"vertical",   source:"construction", curvature:["straight"] },
  buttons:           { source:"construction" },
  belt:              { direction:"horizontal", source:"construction" },
  waist_tie:         { direction:"horizontal", source:"construction" },
  drawstring_waist:  { direction:"horizontal", source:"construction" },
  pockets:           { source:"construction" },
  cargo_pockets:     { source:"construction" },
  heavy_stitching:   { source:"decorative",    rhythm:"regular" },
  metal_hardware:    { source:"decorative" },
  frayed_hem:        { source:"contour",       curvature:["irregular"], character:["chaotic"] },
  asymmetrical_hem:  { direction:"diagonal",   source:"contour" },
  high_waistband:    { direction:"horizontal", source:"construction" },
  cropped_hem:       { direction:"horizontal", source:"contour" },
  deep_neckline:     { direction:"vertical",   source:"contour" },
  v_neckline:        { direction:"diagonal",   source:"contour" },
  scoop_neckline:    { source:"contour",       curvature:["u_curve","arc"] },
  lace_trim:         { source:"decorative",    curvature:["wavy","arc"] },
  lapels:            { direction:"diagonal",   source:"construction" },
  shoulder_pads:     { source:"construction" },
  ruffles:           { source:"decorative",    curvature:["wavy","s_curve"], character:["soft"] },
  lace:              { source:"decorative",    curvature:["wavy","arc"], character:["soft"] },
  ribbons:           { source:"decorative",    curvature:["wavy"] },
  bows:              { source:"decorative",    curvature:["curved"] },
  embroidery:        { source:"decorative",    rhythm:"irregular" },
  pearls:            { source:"decorative",    rhythm:"regular" },
  sequins:           { source:"decorative",    rhythm:"regular" },
  floral_pattern:    { source:"print",         curvature:["curved","irregular"], rhythm:"irregular" },
  botanical_print:   { source:"print",         curvature:["curved","irregular"], rhythm:"irregular" },
  openwork_knit:     { source:"decorative",    rhythm:"dense" },
  eyelet:            { source:"decorative",    rhythm:"regular" },
  smocking:          { source:"construction",  rhythm:"dense", direction:"vertical" },
  smocked:           { source:"construction",  rhythm:"dense" },
  ruched:            { source:"construction",  curvature:["s_curve","c_curve"], character:["soft"] },
  layered_tiers:     { source:"construction",  direction:"horizontal", rhythm:"regular" },
  drawstring_hood:   { source:"construction",  curvature:["c_curve"] },
  zip_closure:       { direction:"vertical",   source:"construction" },
  fly_visible:       { direction:"vertical",   source:"construction" },
  pockets_visible:   { source:"construction" },
  thin_straps:       { source:"construction", curvature:["straight"] },
  thick_straps:      { source:"construction", curvature:["straight"] },
  halter_straps:     { source:"construction", direction:"diagonal" },
};

function enrichLineAnalysis(g) {
  if (!g || typeof g !== "object") return;
  const la = g.line_analysis;
  if (!la || typeof la !== "object") return;

  if (!Array.isArray(la.line_character)) la.line_character = [];
  if (!Array.isArray(la.line_curvature)) la.line_curvature = [];
  if (!la.line_rhythm) la.line_rhythm = "none";
  if (!la.line_length) la.line_length = "mixed";
  if (!Array.isArray(la.line_source)) la.line_source = [];

  const details = [
    ...(g.design_details || []),
    ...(g.identification?.design_details || []),
  ];

  for (const d of details) {
    const map = DETAIL_TO_LINE[d];
    if (!map) continue;
    if (map.character) for (const c of map.character) if (!la.line_character.includes(c)) la.line_character.push(c);
    if (map.curvature) for (const c of map.curvature) if (!la.line_curvature.includes(c)) la.line_curvature.push(c);
    if (map.rhythm && la.line_rhythm === "none") la.line_rhythm = map.rhythm;
    if (map.direction && la.dominant_direction === "mixed") la.dominant_direction = map.direction;
    if (map.source && !la.line_source.includes(map.source)) la.line_source.push(map.source);
  }

  if (Array.isArray(la.line_types)) {
    if (la.line_types.includes("straight") && !la.line_curvature.includes("straight")) la.line_curvature.push("straight");
    if (la.line_types.includes("curved") && !la.line_curvature.includes("arc")) la.line_curvature.push("arc");
    if (la.line_types.includes("broken") && !la.line_curvature.includes("zigzag")) la.line_curvature.push("zigzag");
    if (la.line_types.includes("continuous") && la.line_length === "mixed") la.line_length = "continuous";
    if (la.line_types.includes("interrupted") && la.line_length === "mixed") la.line_length = "interrupted";
  }

  const sa = g.surface_analysis;
  if (sa && typeof sa === "object") {
    if (sa.smoothness === "smooth" && !la.line_character.includes("smooth")) la.line_character.push("smooth");
    if (sa.smoothness === "textured" && !la.line_character.includes("rigid")) la.line_character.push("rigid");
    if (sa.sheen === "glossy" && !la.line_character.includes("sharp")) la.line_character.push("sharp");
    if (sa.sheen === "matte" && !la.line_character.includes("calm")) la.line_character.push("calm");
  }

  const ma = g.movement_analysis;
  if (ma && typeof ma === "object") {
    if (ma.pattern === "swings" || ma.pattern === "flows_independently") {
      if (!la.line_character.includes("dynamic")) la.line_character.push("dynamic");
    }
    if (ma.pattern === "follows_body" && !la.line_character.includes("calm")) la.line_character.push("calm");
    if (ma.pattern === "drapes") {
      if (!la.line_character.includes("soft")) la.line_character.push("soft");
      if (!la.line_curvature.includes("s_curve")) la.line_curvature.push("s_curve");
    }
  }

  if (la.line_character.length === 0) la.line_character.push("calm");
  if (la.line_curvature.length === 0) la.line_curvature.push("straight");
  if (la.line_source.length === 0) la.line_source.push("construction");
  if (la.line_length === "mixed") {
    if (la.dominant_direction === "vertical") la.line_length = "long";
    else if (la.dominant_direction === "horizontal") la.line_length = "medium";
  }

  la.line_character = capArray(uniq(la.line_character.filter((v) => E.line_character.has(v))), 4);
  la.line_curvature = capArray(uniq(la.line_curvature.filter((v) => E.line_curvature.has(v))), 4);
  la.line_source = capArray(uniq(la.line_source.filter((v) => E.line_source.has(v))), 3);
  if (!E.line_rhythm.has(la.line_rhythm)) la.line_rhythm = "none";
  if (!E.line_length.has(la.line_length)) la.line_length = "mixed";

  bump("line_analysis_enriched");
}

/* ============================================================
 * REPORT + DROPPED
 * ============================================================ */
const REPORT = {};
const bump = (k) => { REPORT[k] = (REPORT[k] || 0) + 1; };
const DROPPED = {
  design_details:{}, cut:{}, detail:{}, tag:{}, effect:{}, color:{},
  slot:{}, occasion:{}, material:{}, presentation:{}, relationship:{},
};
function logDrop(bucket, value) {
  if (!value) value = "(empty)";
  DROPPED[bucket][value] = (DROPPED[bucket][value] || 0) + 1;
}
function printDropped() {
  console.log(`\n=== ЧТО УДАЛЕНО (уникальных значений) ===`);
  for (const [bucket, counts] of Object.entries(DROPPED)) {
    const entries = Object.entries(counts).sort((a, b) => b[1] - a[1]);
    if (!entries.length) continue;
    const total = entries.reduce((s, [, n]) => s + n, 0);
    console.log(`\n[${bucket}]  всего: ${total}  уникальных: ${entries.length}`);
    for (const [v, n] of entries.slice(0, 30)) console.log(`  ${String(n).padStart(4)}×  ${v}`);
    if (entries.length > 30) console.log(`  ... ещё ${entries.length - 30} значений`);
  }
}
function printReport() {
  const entries = Object.entries(REPORT).sort((a, b) => b[1] - a[1]);
  if (!entries.length) return;
  console.log(`\nОтчёт по фиксам:`);
  for (const [k, v] of entries) console.log(`  ${k}: ${v}`);
}

/* ============================================================
 * SANITIZE / LOAD / HELPERS
 * ============================================================ */
function sanitize(s) {
  s = s.replace(/^\uFEFF/, "");
  s = s.replace(/\u00a0/g, " ");
  s = s.replace(/[\u201C\u201D]/g, '"').replace(/[\u2018\u2019]/g, "'");
  s = s.replace(/,\s*,/g, ",");
  s = s.replace(/,\s*([}\]])/g, "$1");
  return s;
}
function loadJsonSafe(path) {
  const raw = readFileSync(path, "utf-8");
  const cleaned = sanitize(raw);
  try { return JSON.parse(cleaned); } catch {}
  const errors = [];
  const result = parseJsonc(cleaned, errors, {
    allowTrailingComma: true, disallowComments: false, allowEmptyContent: false,
  });
  if (errors.length === 0 && result !== undefined) return result;
  return JSON.parse(jsonrepair(cleaned));
}
const asArray = (v) => (Array.isArray(v) ? v : []);
const capArray = (arr, n) => (Array.isArray(arr) ? arr.slice(0, n) : arr);
const uniq = (arr) => [...new Set(arr)];
const lower = (v) => String(v || "").toLowerCase();

function normalizeZones(zones) {
  if (!Array.isArray(zones)) return zones;
  let fixed = zones.map((z) => ZONE_ALIASES[z] || z);
  fixed = uniq(fixed);
  const drop = new Set();
  for (const [parent, children] of Object.entries(ZONE_PARENTS)) {
    if (fixed.includes(parent) && children.some((c) => fixed.includes(c))) drop.add(parent);
  }
  return fixed.filter((z) => !drop.has(z));
}
function filterZonesToEnum(zones, enumSet) {
  if (!Array.isArray(zones)) return [];
  const aliased = zones.map((z) => ZONE_ALIASES[z] || z);
  return uniq(aliased.filter((z) => enumSet.has(z)));
}

/* ============================================================
 * coded as:
 * ============================================================ */
function extractCodedAs(v) {
  if (typeof v !== "string") return null;
  const m = v.match(/coded\s+as\s*:\s*([a-z_]+)/i);
  return m ? m[1].toLowerCase().trim() : null;
}
function resolveCodedAs(value, targetEnum) {
  if (typeof value !== "string") return null;
  if (!value.includes("coded as:")) return null;
  const second = extractCodedAs(value);
  if (second && targetEnum.has(second)) return second;
  return null;
}

/* ============================================================
 * HEURISTIC MAPPERS
 * ============================================================ */
function heuristicColor(v) {
  if (COLOR_EXACT[v]) return COLOR_EXACT[v];
  const lo = lower(v);
  if (/pastel|soft_|powder|blush/.test(lo)) return "pastel";
  if (/bright_|vivid|neon|electric|bold/.test(lo)) return "bright_primary";
  if (/dark|deep|black|navy|burgundy|charcoal/.test(lo)) return "dark_palette";
  if (/light_|pale|cream|ivory|white/.test(lo)) return "light_tones";
  if (/earth|olive|khaki|rust|terracotta|beige|brown|tan|taupe|green/.test(lo)) return "earth_tones";
  if (/gray|grey|silver|monochrome/.test(lo)) return "greyscale";
  if (/multicolor|colorful|rainbow|vibrant|floral|print/.test(lo)) return "high_chroma";
  if (/neutral|nude|natural/.test(lo)) return "neutral_palette";
  if (/teal|cyan|aqua|turquoise/.test(lo)) return "bright_primary";
  if (/blue|denim/.test(lo)) return "neutral_palette";
  if (/red|yellow|orange|pink|purple/.test(lo)) return "bright_primary";
  return null;
}
function heuristicMaterial(v) {
  if (MATERIAL_EXACT[v]) return MATERIAL_EXACT[v];
  const lo = lower(v);
  if (/mesh/.test(lo)) return "synthetic_blend";
  if (/flannel/.test(lo)) return "cotton";
  if (/beads?/.test(lo)) return "wood";
  if (/rubber/.test(lo)) return "synthetic_blend";
  if (/sneaker|shoe/.test(lo)) return "leather";
  if (/flowing|drapey|chiffon/.test(lo)) return "chiffon";
  if (/satin/.test(lo)) return "satin";
  if (/silk|rayon|viscose/.test(lo)) return "silk";
  if (/lace/.test(lo)) return "lace";
  if (/tulle/.test(lo)) return "tulle";
  if (/velvet/.test(lo)) return "velvet";
  if (/cashmere/.test(lo)) return "cashmere";
  if (/leather/.test(lo)) return "leather";
  if (/denim/.test(lo)) return "denim";
  if (/canvas/.test(lo)) return "canvas";
  if (/corduroy/.test(lo)) return "corduroy";
  if (/wool/.test(lo)) return "wool";
  if (/tweed/.test(lo)) return "tweed";
  if (/nylon/.test(lo)) return "nylon";
  if (/cotton/.test(lo)) return "cotton";
  if (/jersey/.test(lo)) return "jersey";
  if (/linen/.test(lo)) return "linen";
  if (/knit/.test(lo)) return "knit";
  if (/crochet/.test(lo)) return "openwork_knit";
  if (/straw/.test(lo)) return "straw";
  if (/metal|gold|silver/.test(lo)) return "metal";
  if (/synthetic|polyester|spandex|elastane|performance/.test(lo)) return "synthetic_blend";
  if (/stretch|blend|mix/.test(lo)) return "synthetic_blend";
  if (/woven|weave|plain_weave/.test(lo)) return "cotton";
  if (/fleece|fuzzy/.test(lo)) return "knit";
  return null;
}

/* ============================================================
 * DESIGN DETAIL ROUTER
 * ============================================================ */
const DESIGN_DETAIL_CUT_PATTERN = /^(long_sleeve|short_sleeve|puff_sleeves|puffed_sleeves|cap_sleeves|sleeveless|v_neck|deep_v_neck|round_neck|square_neckline|square_neck|crew_neckline|crew_neck|halter_neck|open_front|open_back|high_neck|high_neckline|cropped_cut|cropped_tank|cropped_cami|cropped_cardigan|cropped_shirt|cropped_knit|cropped|mid_thigh|mid_calf|midi_length|mini_length|maxi_length|knee_length|full_length|floor_length|wide_leg|straight_leg|flared_leg|straight_trousers|straight_hem|strapless|strapless_corset_body|bib_overall|sleeveless_bib|high_waist|high_rise|mid_rise|mid_waist|low_rise|elasticated_waist|snug_fit|fitted_top|fitted_bodice|fitted_pants|fitted_skirt|fitted_jeans|fitted_tank|relaxed_fit|loose_fit|loose_dress|wrap_|knit_cardigan|long_cardigan|long_sleeves|short_sleeves|turtleneck|cowl_neckline|stand_collar|mandarin_collar|scalloped_top|ruffled_shoulders|tiered|tiered_skirt|a_line_flare|a_line|wide_waistband|keyhole_back|back_visible|v_waistband|high_cut_leg|two_piece|camisole|bralette|bikini|monokini|drawstring_waist|drawstring_joggers|drawstring_|front_zipper|diagonal_cutout|strapless_straight)/;

const DESIGN_DETAIL_COLOR_PATTERN = /^(white|black|gold|beige|brown|red|blue|green|orange|pink|purple|teal|gray|grey|silver|nude|light|mid|bright|dark|pastel|plain|medium|deep|soft|pale)_(tone|solid|wash|shade|hue|fade|base|stripes|accent|print)$|^(solid_black|solid_white|solid_gold|solid_brown|solid_gray|all_black|all_white|monochrome|rainbow_stripes|plain_white)$/;

// NEW: двухчастный цвет — light_blue_wash, medium_blue_wash, deep_red
const DESIGN_DETAIL_TWO_PART_COLOR_PATTERN = /^(light|medium|dark|mid|deep|bright|soft|pale)_(blue|gray|grey|green|red|brown|beige|black|white|pink|orange|purple|teal|navy)_(tone|solid|wash|shade|hue|fade|base|stripes|accent|print)$/;

const DESIGN_DETAIL_FIT_PATTERN = /^(relaxed|loose|fitted|slim|oversized|bodycon|straight|tight|snug|form)_fit$|^form_fitting$/;
const DESIGN_DETAIL_MATERIAL_PATTERN = /_like$|_blend$|_weave$|_knit$|_woven$|_openwork$|_body$|_metal$|_straw$|_jersey$|_canvas$|_leather$|_silk$|_wool$|_linen$|_fleece$/;
const DESIGN_DETAIL_JEWELRY_PATTERN = /^(fine|long|thin|thick|small|large|layered|stacked|beaded|gold|silver|rose_gold|metallic|delicate|dangling)_(chain|chains|bands|band|hoops|hoop|pendant|pendants|bracelet|bracelets|necklace|necklaces|ring|rings|earring|earrings|jewelry|jewellery)$|^(bracelets?|necklaces?|earrings?|rings?|chains?|pendants?|hoops?|jewelry|jewellery|bracelet_and_ring|fine_chain|long_chain|gold_bands|hoops|delicate_jewelry)$/;
const DESIGN_DETAIL_SHOE_PATTERN = /^(ankle|thin|thick|wide|narrow|flat|chunky|platform|wedge|stiletto|block|kitten|low|mid|high)_(strap|straps|sole|soles|heel|heels|cuff|cuffs|band|bands)$|^(ankle_strap|ankle_straps|platform_sole|chunky_sole|thick_sole|handheld_strap|flat_sole|kitten_heel|low_heel|mid_heel)$/;
const DESIGN_DETAIL_META_SIZE_PATTERN = /^(thin|thick|wide|narrow|small|large|slim|medium|short|long)_(band|bands|wrap|wraps|edge|edges|brim|brims|crown|crowns|shape|shapes)$/;
const DESIGN_DETAIL_IMPRESSION_PREFIX = /^(minimal|clean|simple|structured|compact|elegant|classic|modern|sporty|unadorned|trendy|polished)_/;
const DESIGN_DETAIL_FINISH_PATTERN = /^(gold|white|black|silver|beige|brown|copper|rose_gold)_(finish|tone|solid|wash|base|accent)$/;
const DESIGN_DETAIL_LOCATION_PATTERN = /^(wrist_placement|ear_placement|both_wrists|left_wrist|right_wrist|chest_placement|neck_placement|finger_placement|ankle_placement|hip_placement|multiple_fingers)$/;
const DESIGN_DETAIL_SINGLE_COLORS = new Set([
  "black","white","gold","silver","beige","brown","red","blue","green","orange",
  "pink","purple","teal","gray","grey","navy","cream","tan","coral","nude",
]);
const FIT_ENUM = new Set(["fitted","relaxed","loose","oversized","bodycon","straight"]);

function routeDesignDetail(v, garment, gc) {
  if (!v) return { action: "drop_unknown" };
  const lo = lower(v);

  if (IMPRESSION_MAP[lo]) {
    const success = routeImpression(v, garment);
    if (success) return { action: "routed_to_visual_character", target: IMPRESSION_MAP[lo] };
    return { action: "routed_to_visual_character_fail" };
  }

  if (DESIGN_DETAIL_FINISH_PATTERN.test(lo) && garment?.appearance?.colors) {
    const baseColor = lo.split("_")[0];
    const secondary = garment.appearance.colors.secondary;
    if (Array.isArray(secondary) && !secondary.includes(baseColor)) {
      secondary.push(baseColor);
      return { action: "routed_to_colors", target: baseColor };
    }
    return { action: "routed_to_colors_dup" };
  }

  // NEW: light_blue_wash → blue
  if (DESIGN_DETAIL_TWO_PART_COLOR_PATTERN.test(lo) && garment?.appearance?.colors) {
    const baseColor = lo.split("_")[1];
    const secondary = garment.appearance.colors.secondary;
    if (Array.isArray(secondary) && !secondary.includes(baseColor)) {
      secondary.push(baseColor);
      return { action: "routed_to_colors", target: baseColor };
    }
    return { action: "routed_to_colors_dup" };
  }

  if (DESIGN_DETAIL_LOCATION_PATTERN.test(lo)) return { action: "drop_location" };

  if (DESIGN_DETAIL_SINGLE_COLORS.has(lo) && garment?.appearance?.colors) {
    const secondary = garment.appearance.colors.secondary;
    if (Array.isArray(secondary) && !secondary.includes(lo)) {
      secondary.push(lo);
      return { action: "routed_to_colors", target: lo };
    }
    return { action: "routed_to_colors_dup" };
  }

  if (DESIGN_DETAIL_FIT_PATTERN.test(lo)) {
    const fitValue = lo.replace("_fit", "").replace("form_fitting", "fitted");
    if (garment && (!garment.fit || garment.fit === "unknown") && FIT_ENUM.has(fitValue)) {
      garment.fit = fitValue;
      return { action: "routed_to_fit", target: fitValue };
    }
    return { action: "drop_fit" };
  }

  if (DESIGN_DETAIL_JEWELRY_PATTERN.test(lo)) {
    const mapped = DETAIL_ALIASES[v] || DETAIL_ALIASES[lo] || "delicate_jewelry";
    if (E.detail_coding.has(mapped) && gc && Array.isArray(gc.detail_coding)) {
      if (gc.detail_coding.length < 8 && !gc.detail_coding.includes(mapped)) {
        gc.detail_coding.push(mapped);
        return { action: "routed_to_detail", target: mapped };
      }
      return { action: "routed_to_detail_full", target: mapped };
    }
    return { action: "drop_jewelry" };
  }

  if (DESIGN_DETAIL_SHOE_PATTERN.test(lo)) {
    const mapped = CUT_TO_DETAIL[v] || CUT_TO_DETAIL[lo] || "high_heel";
    if (E.detail_coding.has(mapped) && gc && Array.isArray(gc.detail_coding)) {
      if (gc.detail_coding.length < 8 && !gc.detail_coding.includes(mapped)) {
        gc.detail_coding.push(mapped);
        return { action: "routed_to_detail", target: mapped };
      }
      return { action: "routed_to_detail_full", target: mapped };
    }
    return { action: "drop_shoe" };
  }

  if (DESIGN_DETAIL_META_SIZE_PATTERN.test(lo)) {
    const size = lo.split("_")[0];
    const la = garment?.line_analysis;
    if (la && (size === "thin" || size === "slim")) {
      if (!la.line_weight || la.line_weight === "medium") {
        la.line_weight = "thin";
        return { action: "routed_to_line_weight", target: "thin" };
      }
    }
    if (la && (size === "thick" || size === "wide")) {
      if (!la.line_weight || la.line_weight === "medium") {
        la.line_weight = "thick";
        return { action: "routed_to_line_weight", target: "thick" };
      }
    }
    return { action: "drop_meta_size" };
  }

  if (DESIGN_DETAIL_MATERIAL_PATTERN.test(lo)) {
    const m = heuristicMaterial(v);
    if (m && E.material_coding.has(m) && gc) {
      if (Array.isArray(gc.material_coding) && !gc.material_coding.includes(m)) {
        gc.material_coding.push(m);
        return { action: "routed_to_material", target: m };
      }
      return { action: "routed_to_material_dup" };
    }
    return { action: "drop_material" };
  }

  if (DESIGN_DETAIL_CUT_PATTERN.test(lo) &&
      !/_(hair|nails|tone|solid|wash|look|fit|print|metal|straw|jersey|canvas|leather|silk|wool|linen|chain|band|hoop|pendant|bracelet|necklace|ring|earring)$/.test(lo)) {
    const mapped = CUT_ENUM_ALIASES[v] || CUT_ENUM_ALIASES[lo] ||
                   CUT_TO_DETAIL[v] || CUT_TO_DETAIL[lo];
    if (!mapped) return { action: "drop_cut_no_target" };

    if (E.cut_coding.has(mapped) && gc && Array.isArray(gc.cut_coding)) {
      if (gc.cut_coding.length < 12 && !gc.cut_coding.includes(mapped)) {
        gc.cut_coding.push(mapped);
        return { action: "routed_to_cut", target: mapped };
      }
      if (E.detail_coding.has(mapped) &&
          Array.isArray(gc.detail_coding) &&
          gc.detail_coding.length < 8 &&
          !gc.detail_coding.includes(mapped)) {
        gc.detail_coding.push(mapped);
        return { action: "routed_to_detail_from_cut", target: mapped };
      }
      return { action: "routed_to_cut_full", target: mapped };
    }

    if (E.detail_coding.has(mapped) && gc && Array.isArray(gc.detail_coding)) {
      if (gc.detail_coding.length < 8 && !gc.detail_coding.includes(mapped)) {
        gc.detail_coding.push(mapped);
        return { action: "routed_to_detail", target: mapped };
      }
      return { action: "routed_to_detail_full", target: mapped };
    }

    return { action: "drop_cut_no_target" };
  }

  if (DESIGN_DETAIL_COLOR_PATTERN.test(lo)) {
    if (garment?.appearance?.colors) {
      const baseColor = lo.split("_")[0];
      const secondary = garment.appearance.colors.secondary;
      if (Array.isArray(secondary) && !secondary.includes(baseColor)) {
        secondary.push(baseColor);
        return { action: "routed_to_colors", target: baseColor };
      }
      return { action: "routed_to_colors_dup" };
    }
    return { action: "drop_color" };
  }

  if (DESIGN_DETAIL_MATERIAL_PATTERN.test(lo)) {
    const m = heuristicMaterial(v);
    if (m && E.material_coding.has(m) && gc) {
      if (Array.isArray(gc.material_coding) && !gc.material_coding.includes(m)) {
        gc.material_coding.push(m);
        return { action: "routed_to_material", target: m };
      }
      return { action: "routed_to_material_dup" };
    }
    return { action: "drop_material" };
  }

  if (DESIGN_DETAIL_IMPRESSION_PREFIX.test(lo)) {
    const success = routeImpression(v, garment);
    if (success) return { action: "routed_to_visual_character", target: lo };
    return { action: "drop_noise" };
  }

  if (/^(high|long|short|mid)_(bun|hair|nails|wavy_hair|loose_hair|blonde|wavy_blonde)/.test(lo)) {
    return { action: "drop_person" };
  }

  const finalCut = CUT_ENUM_ALIASES[v] || CUT_ENUM_ALIASES[lo] ||
                   CUT_TO_DETAIL[v] || CUT_TO_DETAIL[lo];
  if (finalCut) {
    if (E.cut_coding.has(finalCut) && gc && Array.isArray(gc.cut_coding)) {
      if (gc.cut_coding.length < 12 && !gc.cut_coding.includes(finalCut)) {
        gc.cut_coding.push(finalCut);
        return { action: "routed_to_cut_fallback", target: finalCut };
      }
      if (E.detail_coding.has(finalCut) &&
          Array.isArray(gc.detail_coding) &&
          gc.detail_coding.length < 8 &&
          !gc.detail_coding.includes(finalCut)) {
        gc.detail_coding.push(finalCut);
        return { action: "routed_to_detail_from_cut", target: finalCut };
      }
      return { action: "routed_to_cut_full", target: finalCut };
    }
    if (E.detail_coding.has(finalCut) && gc && Array.isArray(gc.detail_coding)) {
      if (gc.detail_coding.length < 8 && !gc.detail_coding.includes(finalCut)) {
        gc.detail_coding.push(finalCut);
        return { action: "routed_to_detail_fallback", target: finalCut };
      }
      return { action: "routed_to_detail_full", target: finalCut };
    }
  }

  if (v in DETAIL_ALIASES) {
    const m = DETAIL_ALIASES[v];
    if (m && E.detail_coding.has(m) && gc && Array.isArray(gc.detail_coding)) {
      if (gc.detail_coding.length < 8 && !gc.detail_coding.includes(m)) {
        gc.detail_coding.push(m);
        return { action: "routed_to_detail_fallback", target: m };
      }
      return { action: "routed_to_detail_full", target: m };
    }
    return { action: "drop_detail_no_target" };
  }

  return { action: "drop_unknown" };
}

function heuristicDesignDetail(v, garment, gc) {
  if (E.design_details.has(v)) return v;
  if (v in DETAIL_ALIASES) return DETAIL_ALIASES[v];
  if (CUT_TO_DETAIL[v]) return CUT_TO_DETAIL[v];

  const lo = lower(v);
  if (DETAIL_ALIASES[lo]) return DETAIL_ALIASES[lo];
  if (CUT_TO_DETAIL[lo]) return CUT_TO_DETAIL[lo];

  const route = routeDesignDetail(v, garment, gc);
  if (route.action.startsWith("routed_")) {
    bump("design_details_" + route.action);
    return null;
  }
  if (route.action.startsWith("drop_")) {
    bump("design_details_" + route.action);
    if (route.action === "drop_noise" || route.action === "drop_person" ||
        route.action === "drop_location" || route.action === "drop_meta_size") {
      // не логируем
    } else {
      logDrop("design_details", v);
    }
    return null;
  }
  return null;
}

/* ============================================================
 * FIX subject_type + category
 * ============================================================ */
function fixSubjectTypeAndCategory(subj) {
  if (!subj || typeof subj !== "object") return;
  const g = subj.garment;
  if (!g || !g.identification) return;
  let cat = g.identification.category;
  if (!E.category.has(cat)) {
    const c = lower(cat);
    if (c === "romper" || c === "jumpsuit") cat = "dress";
    else if (c === "hat" || c === "bag" || c === "clutch") cat = "accessory";
    else if (["heels","sandals","sneakers","boots","flats"].includes(c)) cat = "footwear";
    else cat = "unknown";
    g.identification.category = cat;
    bump("category_fixed");
  }
  let expected = null;
  if (cat === "footwear") expected = "footwear";
  else if (cat === "accessory") expected = "accessory";
  else if (["top","bottom","outerwear","dress"].includes(cat)) expected = "garment";
  if (expected && subj.subject_type !== expected) {
    subj.subject_type = expected;
    bump("subject_type_fixed");
  }
}

/* ============================================================
 * FIX gender_coding
 * ============================================================ */
function fixCutCoding(gc) {
  const cut = asArray(gc.cut_coding);
  const detail = asArray(gc.detail_coding);
  const newCut = [];
  const newDetail = [...detail];

  for (const t of cut) {
    const coded = resolveCodedAs(t, E.cut_coding);
    if (coded) {
      if (!newCut.includes(coded)) newCut.push(coded);
      bump("cut_coded_as_fixed");
      continue;
    }

    if (E.cut_coding.has(t)) {
      if (!newCut.includes(t)) newCut.push(t);
      continue;
    }

    const aliasTarget = CUT_ENUM_ALIASES[t];
    if (aliasTarget) {
      if (E.cut_coding.has(aliasTarget)) {
        if (!newCut.includes(aliasTarget)) newCut.push(aliasTarget);
        bump("cut_mapped");
        continue;
      }
      if (E.detail_coding.has(aliasTarget)) {
        if (!newDetail.includes(aliasTarget)) newDetail.push(aliasTarget);
        bump("cut_mapped_to_detail");
        continue;
      }
    }

    if (CUT_TO_DETAIL[t]) {
      const mapped = CUT_TO_DETAIL[t];
      if (mapped && E.detail_coding.has(mapped) && !newDetail.includes(mapped)) {
        newDetail.push(mapped);
      }
      bump("cut_mapped");
      continue;
    }

    logDrop("cut", t);
  }

  gc.cut_coding = capArray(uniq(newCut), 12);
  gc.detail_coding = capArray(uniq(newDetail), 8);
}

function fixDetailCoding(gc) {
  const out = [];
  for (const t of asArray(gc.detail_coding)) {
    const coded = resolveCodedAs(t, E.detail_coding);
    if (coded) { out.push(coded); bump("detail_coded_as_fixed"); continue; }

    if (E.detail_coding.has(t)) { out.push(t); continue; }
    if (t in DETAIL_ALIASES) {
      const m = DETAIL_ALIASES[t];
      if (m && E.detail_coding.has(m)) { out.push(m); bump("detail_mapped"); }
      else bump("detail_dropped");
      continue;
    }
    if (CUT_TO_DETAIL[t] && E.detail_coding.has(CUT_TO_DETAIL[t])) {
      out.push(CUT_TO_DETAIL[t]); bump("detail_via_cut_mapped"); continue;
    }
    logDrop("detail", t);
  }
  gc.detail_coding = capArray(uniq(out), 8);
}
function fixColorCoding(gc) {
  const out = [];
  for (const v of asArray(gc.color_coding)) {
    if (E.color_coding.has(v)) { out.push(v); continue; }
    const m = heuristicColor(v);
    if (m) { out.push(m); bump("color_mapped"); } else logDrop("color", v);
  }
  gc.color_coding = uniq(out);
}
function fixMaterialCoding(gc) {
  const out = [];
  for (const v of asArray(gc.material_coding)) {
    if (E.material_coding.has(v)) { out.push(v); continue; }
    const m = heuristicMaterial(v);
    if (m) { out.push(m); bump("material_mapped"); } else logDrop("material", v);
  }
  gc.material_coding = uniq(out);
}
function fixPresentationCoding(gc) {
  const out = [];
  for (const v of asArray(gc.presentation_coding)) {
    const coded = resolveCodedAs(v, E.presentation_coding);
    if (coded) { out.push(coded); bump("presentation_coded_as_fixed"); continue; }

    if (E.presentation_coding.has(v)) { out.push(v); continue; }
    if (PRESENTATION_ALIASES[v] && E.presentation_coding.has(PRESENTATION_ALIASES[v])) {
      out.push(PRESENTATION_ALIASES[v]); bump("presentation_mapped"); continue;
    }
    logDrop("presentation", v);
  }
  gc.presentation_coding = capArray(uniq(out), 3);
}
function fixSilhouetteEmphasis(gc) {
  gc.silhouette_emphasis = capArray(
    uniq(asArray(gc.silhouette_emphasis).filter((v) => E.silhouette_emphasis.has(v))), 8
  );
}
function fixBuildCoding(gc) {
  gc.build_coding = capArray(
    uniq(asArray(gc.build_coding).filter((v) => E.build_coding.has(v))), 4
  );
}
function fixZonesExposedCovered(gc) {
  let covered = filterZonesToEnum(normalizeZones(gc.covered_zones), E.covered_zones);
  let exposed = filterZonesToEnum(normalizeZones(gc.exposed_zones), E.exposed_zones);
  const expSet = new Set(exposed);
  covered = covered.filter((z) => !expSet.has(z));
  gc.covered_zones = uniq(covered);
  gc.exposed_zones = uniq(exposed);
}
function fixGenderCoding(gc) {
  if (!gc || typeof gc !== "object") return;
  fixSilhouetteEmphasis(gc);
  fixZonesExposedCovered(gc);
  fixCutCoding(gc);
  fixDetailCoding(gc);
  fixColorCoding(gc);
  fixMaterialCoding(gc);
  fixPresentationCoding(gc);
  fixBuildCoding(gc);
}

/* ============================================================
 * FIX garment enums
 * ============================================================ */
function fixGarmentEnums(g, gc) {
  if (!g || typeof g !== "object") return;
  if (g.fit && !E.fit.has(g.fit)) {
    const f = lower(g.fit);
    if (f.includes("fitted")) g.fit = "fitted";
    else if (f.includes("loose")) g.fit = "loose";
    else if (f.includes("relaxed")) g.fit = "relaxed";
    else if (f.includes("bodycon")) g.fit = "bodycon";
    else if (f.includes("oversized")) g.fit = "oversized";
    else if (f.includes("straight")) g.fit = "straight";
    else g.fit = "unknown";
    bump("fit_fixed");
  }
  const ca = g.color_analysis;
  if (ca && typeof ca === "object") {
    if (!E.color_analysis_temperature.has(ca.temperature)) ca.temperature = "neutral";
    if (!E.color_analysis_depth.has(ca.depth)) ca.depth = "medium";
    if (!E.color_analysis_saturation.has(ca.saturation)) ca.saturation = "muted";
    if (!E.color_analysis_brightness.has(ca.brightness)) ca.brightness = "soft";
    if (!E.color_analysis_contrast_role.has(ca.contrast_role)) ca.contrast_role = "unknown";
  }
  const la = g.line_analysis;
  if (la && typeof la === "object") {
    if (!E.line_direction.has(la.dominant_direction)) la.dominant_direction = "mixed";
    if (Array.isArray(la.line_types)) la.line_types = capArray(uniq(la.line_types.filter((v) => E.line_types.has(v))), 4);
    if (!E.line_weight.has(la.line_weight)) la.line_weight = "medium";
  }
  const sa = g.surface_analysis;
  if (sa && typeof sa === "object") {
    if (!E.surface_smoothness.has(sa.smoothness)) sa.smoothness = "smooth";
    if (!E.surface_sheen.has(sa.sheen)) sa.sheen = "matte";
    if (!E.surface_transparency.has(sa.transparency)) sa.transparency = "opaque";
    if (!E.surface_pile.has(sa.pile)) sa.pile = "none";
    if (!E.surface_reflectivity.has(sa.reflectivity)) sa.reflectivity = "low";
  }
  const ma = g.movement_analysis;
  if (ma && typeof ma === "object") {
    if (!E.movement_static_or_dynamic.has(ma.static_or_dynamic)) ma.static_or_dynamic = "static";
    if (!E.movement_pattern.has(ma.pattern)) ma.pattern = "follows_body";
    if (!E.movement_speed.has(ma.speed)) ma.speed = "slow";
    if (!E.movement_amplitude.has(ma.amplitude)) ma.amplitude = "small";
  }
  const gbr = g.garment_body_relationship;
  if (gbr && Array.isArray(gbr.observed_effects)) {
    gbr.observed_effects = gbr.observed_effects.filter((e) => e && E.garment_body_effect_type.has(e.type));
    const types = gbr.observed_effects.map((e) => e.type);
    if (types.includes("emphasizes_line") && types.includes("hides_contour")) {
      gbr.observed_effects = gbr.observed_effects.filter((e) => e.type !== "emphasizes_line");
      bump("line_vs_contour");
    }
  }
  if (Array.isArray(g.design_details)) {
    const out = [];
    for (const d of g.design_details) {
      const m = heuristicDesignDetail(d, g, gc);
      if (m) { out.push(m); bump("design_details_mapped"); }
    }
    g.design_details = uniq(out);
  }
}

/* ============================================================
 * FIX person
 * ============================================================ */
const FOOTWEAR_WORDS = /\b(sneakers?|sandals?|boots?|heels?|flats?|shoes?|loafers?|pumps?|espadrilles?|mules?|slippers?)\b/i;
const ACCESSORY_WORDS = /\b(earrings?|necklaces?|bracelets?|watches?|watch|rings?|bags?|clutch(?:es)?|hats?|caps?|jewelry|jewellery|chains?|pendants?|hoops?|sunglasses|scarves?|scarf|belts?)\b/i;
const LOCATION_WORDS = /\b(elevator|beach|street|sidewalk|stair(?:s|case)?|interior|room|living room|studio|backdrop|wall|pavement|garden|forest|outdoor|indoor|set|setting|framing|camera|angle|frame|floor|concrete|brick|shutter|door|step|ground|palm|plant|vase|sofa|chair|railing|checkered)\b/i;

function cleanVisualContext(arr) {
  if (!Array.isArray(arr)) return arr;
  const out = [];
  for (const item of arr) {
    if (typeof item !== "string") continue;
    if (LOCATION_WORDS.test(item)) { bump("visual_context_dropped"); continue; }
    out.push(item);
  }
  return out;
}
function cleanClothingBasedCues(arr) {
  if (!Array.isArray(arr)) return arr;
  const out = [];
  for (const item of arr) {
    if (typeof item !== "string") continue;
    if (FOOTWEAR_WORDS.test(item) || ACCESSORY_WORDS.test(item)) { bump("clothing_cues_dropped"); continue; }
    out.push(item);
  }
  return out;
}
function fixPerson(person) {
  if (!person || typeof person !== "object") return;
  const v = person.visibility;
  if (v && typeof v === "object") {
    v.visible_regions = filterZonesToEnum(v.visible_regions, E.visibility_region);
    v.partial_regions = filterZonesToEnum(v.partial_regions, E.visibility_region);
    v.hidden_regions = filterZonesToEnum(v.hidden_regions, E.visibility_region);
    const vis = new Set(v.visible_regions);
    v.partial_regions = v.partial_regions.filter((z) => !vis.has(z));
    const used = new Set([...v.visible_regions, ...v.partial_regions]);
    v.hidden_regions = v.hidden_regions.filter((z) => !used.has(z));
  }
  const g = person.gesture_analysis;
  if (g && typeof g === "object") {
    if (g.type !== undefined) { if (g.gesture_type === undefined) g.gesture_type = g.type; delete g.type; }
    if (g.description !== undefined) { if (g.gesture_description === undefined) g.gesture_description = g.description; delete g.description; }
    if (!Array.isArray(g.visual_purpose)) g.visual_purpose = [];
    if (typeof g.interaction_with_clothing !== "string") g.interaction_with_clothing = "";
  }
  if (person.pose_analysis && Array.isArray(person.pose_analysis.pose_language)) {
    person.pose_analysis.pose_language = person.pose_analysis.pose_language.filter((x) => E.pose_language.has(x));
  }
  if (person.pose && typeof person.pose.orientation === "string") {
    const o = lower(person.pose.orientation);
    if (o.includes("back") && o.includes("camera") && person.pose.orientation !== "back to camera") {
      person.pose.orientation = "back to camera"; bump("orientation_fixed");
    }
  }
  if (person.presentation && typeof person.presentation === "object") {
    person.presentation.visual_context = cleanVisualContext(person.presentation.visual_context);
    person.presentation.clothing_based_cues = cleanClothingBasedCues(person.presentation.clothing_based_cues);
  }
}

/* ============================================================
 * FIX photo_aspects
 * ============================================================ */
function fixPhotoAspects(photo) {
  const pa = photo.photo_aspects;
  if (!pa || typeof pa !== "object") return;
  if (pa.scene?.location_type && !E.location_type.has(pa.scene.location_type)) {
    const l = lower(pa.scene.location_type);
    if (l.includes("indoor")) pa.scene.location_type = "indoor";
    else if (l.includes("outdoor")) pa.scene.location_type = "outdoor";
    else if (l.includes("studio")) pa.scene.location_type = "studio";
    else pa.scene.location_type = "unknown";
  }
  const c = pa.composition;
  if (c && typeof c === "object") {
    if (!E.orientation.has(c.orientation)) {
      const o = lower(c.orientation);
      if (o.includes("portrait")) c.orientation = "portrait";
      else if (o.includes("landscape")) c.orientation = "landscape";
      else if (o.includes("square")) c.orientation = "square";
      else c.orientation = "portrait";
    }
    if (!E.camera_angle.has(c.camera_angle)) {
      const a = lower(c.camera_angle);
      if (a.includes("eye") || a.includes("level")) c.camera_angle = "eye-level";
      else if (a.includes("high")) c.camera_angle = "high";
      else if (a.includes("low")) c.camera_angle = "low";
      else c.camera_angle = "unknown";
    }
    if (Array.isArray(c.cropped_regions)) c.cropped_regions = normalizeZones(c.cropped_regions);
    if (Array.isArray(c.included_regions)) c.included_regions = normalizeZones(c.included_regions);
  }
  const svc = pa.style_visual_context;
  if (svc && Array.isArray(svc.tags)) {
    const out = [];
    for (const t of svc.tags) {
      if (E.style_visual_context_tags.has(t)) { out.push(t); continue; }
      const lo = lower(t);
      if (E.style_visual_context_tags.has(lo)) { out.push(lo); continue; }
      if (TAG_ALIASES[lo] && E.style_visual_context_tags.has(TAG_ALIASES[lo])) {
        out.push(TAG_ALIASES[lo]); bump("tag_mapped"); continue;
      }
      logDrop("tag", t);
    }
    svc.tags = uniq(out);
  }
}

/* ============================================================
 * FIX style / formality / occasion
 * ============================================================ */
function fixStyleClassification(sc) {
  if (!sc || typeof sc !== "object") return;
  if (!E.primary_category.has(sc.primary_category)) {
    const p = lower(sc.primary_category);
    if (p === "semi_formal" || p === "semi-formal") sc.primary_category = "smart_casual";
    else if (p.includes("boho")) sc.primary_category = "boho";
    else if (p.includes("minimal")) sc.primary_category = "minimalist";
    else if (p.includes("athleisure")) sc.primary_category = "athleisure";
    else if (p.includes("sport")) sc.primary_category = "sporty";
    else if (p.includes("street")) sc.primary_category = "streetwear";
    else if (p.includes("romantic")) sc.primary_category = "romantic";
    else sc.primary_category = "casual";
    bump("primary_category_fixed");
  }
  if (Array.isArray(sc.secondary_tags)) {
    const out = [];
    for (const t of sc.secondary_tags) {
      if (E.secondary_tags.has(t)) out.push(t);
      else { const lo = lower(t); if (E.secondary_tags.has(lo)) out.push(lo); }
    }
    sc.secondary_tags = capArray(uniq(out), 5);
  } else sc.secondary_tags = [];
}
function fixFormality(photo) {
  if (photo.formality_level && !E.formality_level.has(photo.formality_level)) {
    const f = lower(photo.formality_level);
    if (f.includes("very")) photo.formality_level = "very_casual";
    else if (f.includes("business")) photo.formality_level = "business_casual";
    else if (f.includes("smart")) photo.formality_level = "smart_casual";
    else if (f.includes("formal")) photo.formality_level = "formal";
    else if (f.includes("evening")) photo.formality_level = "evening";
    else photo.formality_level = "casual";
  }
}
function fixOccasion(oc) {
  if (!oc || typeof oc !== "object") return;
  if (Array.isArray(oc.occasion_fit)) {
    const out = [];
    for (const o of oc.occasion_fit) {
      if (E.occasion_fit.has(o)) { out.push(o); continue; }
      const lo = lower(o);
      if (E.occasion_fit.has(lo)) { out.push(lo); continue; }
      if (OCCASION_ALIASES[lo] && E.occasion_fit.has(OCCASION_ALIASES[lo])) {
        out.push(OCCASION_ALIASES[lo]); bump("occasion_mapped"); continue;
      }
      logDrop("occasion", o);
    }
    oc.occasion_fit = uniq(out);
  }
  if (oc.season && !E.season.has(oc.season)) {
    const s = lower(oc.season);
    if (E.season.has(s)) oc.season = s;
    else if (s === "all_seasons") oc.season = "all_season";
    else oc.season = "unknown";
  }
  if (oc.climate_hint && !E.climate_hint.has(oc.climate_hint)) {
    const ch = lower(oc.climate_hint);
    if (E.climate_hint.has(ch)) oc.climate_hint = ch;
    else if (ch === "temperate") oc.climate_hint = "mild";
    else oc.climate_hint = "unknown";
  }
}

/* ============================================================
 * FIX outfit_formula / principles
 * ============================================================ */
function fixOutfitFormula(of) {
  if (!of || typeof of !== "object") return;
  const fixSlots = (arr) => {
    const out = [];
    for (const s of asArray(arr)) {
      if (E.slots.has(s)) { out.push(s); continue; }
      if (SLOT_ALIASES[s] && E.slots.has(SLOT_ALIASES[s])) { out.push(SLOT_ALIASES[s]); bump("slot_mapped"); continue; }
      logDrop("slot", s);
    }
    return uniq(out);
  };
  of.slots_filled = fixSlots(of.slots_filled);
  of.slots_missing = fixSlots(of.slots_missing);
  of.slots_not_observed = fixSlots(of.slots_not_observed);
  if (!E.silhouette_shape.has(of.silhouette_shape)) {
    const s = lower(of.silhouette_shape);
    if (s.includes("hourglass")) of.silhouette_shape = "hourglass";
    else if (s.includes("trapezoid")) of.silhouette_shape = "trapezoid";
    else if (s.includes("inverted")) of.silhouette_shape = "inverted_triangle";
    else if (s.includes("rectangle")) of.silhouette_shape = "rectangle";
    else if (s.includes("a_line") || s.includes("a-line") || s.includes("a line")) of.silhouette_shape = "a_line";
    else if (s.includes("column") || s.includes("straight") || s.includes("flare") || s.includes("shift") || s.includes("sheath") || s.includes("pencil") || s.includes("bib")) of.silhouette_shape = "column";
    else of.silhouette_shape = "unknown";
    bump("silhouette_shape_fixed");
  }
}
function fixPrinciples(photo) {
  if (Array.isArray(photo.principles_present)) {
    photo.principles_present = capArray(
      uniq(photo.principles_present.filter((p) => E.principles_present.has(p))), 6
    );
  }
}

/* ============================================================
 * FIX relationships / effects / kft / multi / cropped-hidden
 * ============================================================ */
function fixRelationships(photo) {
  const seen = new Set();
  const out = [];
  for (const r of asArray(photo.relationships)) {
    if (!r || typeof r !== "object") continue;
    if (!E.relationship_type.has(r.type)) {
      if (r.type === "displayed_as") continue;
      if (RELATIONSHIP_ALIASES[r.type]) { r.type = RELATIONSHIP_ALIASES[r.type]; bump("relationship_mapped"); }
      else { logDrop("relationship", r.type); continue; }
    }
    if (r.subject_from === r.subject_to) continue;
    const key = `${r.type}|${r.subject_from}|${r.subject_to}`;
    if (seen.has(key)) continue;
    seen.add(key); out.push(r);
  }
  photo.relationships = out;
}
function fixDerivedEffects(photo) {
  const seen = new Set();
  const out = [];
  for (const e of asArray(photo.derived_visual_effects)) {
    if (!e || typeof e !== "object") continue;
    if (!E.effect.has(e.effect)) {
      if (EFFECT_ALIASES[e.effect]) { e.effect = EFFECT_ALIASES[e.effect]; bump("effect_mapped"); }
      else { logDrop("effect", e.effect); continue; }
    }
    if (!Array.isArray(e.causes)) e.causes = [];
    const key = `${e.effect}|${e.causes.join("|")}`;
    if (seen.has(key)) continue;
    seen.add(key); out.push(e);
  }
  photo.derived_visual_effects = out;
}
const BODY_ZONE_WORDS = new Set([
  "midriff","waist","chest","thighs","calves","shoulders","hips","legs",
  "arms","torso","neck","back","abdomen","knees","ankles",
]);
const COMPOSITION_WORDS = /\b(flat lay|flat-lay|rear view|front view|full body|centered|centred|side view|portrait|landscape|close-up|close up)\b/i;
function fixKeyFashionTerms(photo) {
  const ova = photo.outfit_visual_analysis;
  if (ova && Array.isArray(ova.key_fashion_terms)) {
    const out = [];
    for (const t of ova.key_fashion_terms) {
      const lo = lower(t);
      if (BODY_ZONE_WORDS.has(lo)) { bump("kft_zone_dropped"); continue; }
      if (COMPOSITION_WORDS.test(lo)) { bump("kft_comp_dropped"); continue; }
      out.push(t);
    }
    ova.key_fashion_terms = capArray(out, 15);
  }
}
function fixMultiPerson(photo) {
  if (photo.is_multi_person === true) {
    delete photo.style_classification;
    delete photo.gender_coding;
    delete photo.outfit_formula;
    delete photo.principles_present;
    delete photo.formality_level;
    delete photo.occasion_context;
  }
}
function fixCroppedHiddenConflict(photo) {
  const c = photo.photo_aspects?.composition;
  if (!c || !Array.isArray(c.cropped_regions)) return;
  const cropped = new Set(c.cropped_regions);
  for (const subj of asArray(photo.subjects)) {
    if (subj?.subject_type === "person" && subj.person?.visibility?.hidden_regions) {
      subj.person.visibility.hidden_regions = subj.person.visibility.hidden_regions.filter((z) => !cropped.has(z));
    }
  }
}
function fixMeta(photo, fname) {
  if (!photo.file_name && fname) photo.file_name = fname;
  if (photo.schema_version === undefined) photo.schema_version = 5;
}

/* ============================================================
 * PROCESS
 * ============================================================ */
function processSubject(subj, gc) {
  if (!subj || typeof subj !== "object") return;
  fixSubjectTypeAndCategory(subj);
  if (subj.subject_type === "person" && subj.person) fixPerson(subj.person);
  if (subj.garment) {
    fixGarmentEnums(subj.garment, gc);
    enrichLineAnalysis(subj.garment);
  }
}
function processPhoto(photo, fname) {
  if (!photo || typeof photo !== "object") return photo;
  fixMeta(photo, fname);
  fixPhotoAspects(photo);
  fixMultiPerson(photo);
  if (photo.gender_coding) fixGenderCoding(photo.gender_coding);
  if (photo.style_classification) fixStyleClassification(photo.style_classification);
  if (photo.formality_level) fixFormality(photo);
  if (photo.occasion_context) fixOccasion(photo.occasion_context);
  if (photo.outfit_formula) fixOutfitFormula(photo.outfit_formula);
  fixPrinciples(photo);

  const gc = photo.gender_coding || null;
  for (const subj of asArray(photo.subjects)) processSubject(subj, gc);

  fixRelationships(photo);
  fixDerivedEffects(photo);
  fixKeyFashionTerms(photo);
  fixCroppedHiddenConflict(photo);
  return photo;
}
function processDocument(doc, fname) {
  if (Array.isArray(doc)) return doc.map((p) => processPhoto(p, fname));
  if (doc && typeof doc === "object" && Array.isArray(doc.photos)) {
    doc.photos = doc.photos.map((p) => processPhoto(p, fname));
    return doc;
  }
  if (doc && typeof doc === "object") return processPhoto(doc, fname);
  throw new Error(`Неизвестный формат: ${typeof doc}`);
}

/* ============================================================
 * MAIN
 * ============================================================ */
const srcStat = statSync(SRC);
if (srcStat.isDirectory()) {
  if (!existsSync(DST)) mkdirSync(DST, { recursive: true });
  const files = readdirSync(SRC).filter((f) => f.endsWith(".json"));
  console.log(`Папка:    ${SRC}`);
  console.log(`Куда:     ${DST}`);
  console.log(`Файлов:   ${files.length}\n`);
  let ok = 0, fail = 0;
  const failedFiles = [];
  const failedDir = join(DST, "failed");
  for (const f of files) {
    console.log(`→ ${f}`);
    try {
      const doc = loadJsonSafe(join(SRC, f));
      const fixed = processDocument(doc, f);
      writeFileSync(join(DST, f), JSON.stringify(fixed, null, 2), "utf-8");
      console.log(`  ✓`); ok++;
    } catch (e) {
      console.error(`  ✗ ${e.message}`);
      fail++;
      failedFiles.push({ file: f, error: e.message });
      if (!existsSync(failedDir)) mkdirSync(failedDir, { recursive: true });
      try {
        const raw = readFileSync(join(SRC, f), "utf-8");
        writeFileSync(join(failedDir, f), raw, "utf-8");
      } catch {}
    }
  }
  console.log(`\nИтого: ok=${ok}, fail=${fail}`);
  if (failedFiles.length) {
    console.log(`\n=== УПАВШИЕ ФАЙЛЫ ===`);
    for (const ff of failedFiles) console.log(`  ${ff.file} → ${ff.error}`);
  }
  printReport();
  printDropped();
  process.exit(0);
}
console.log(`Файл:  ${SRC}`);
console.log(`Куда:  ${DST}`);
try {
  const doc = loadJsonSafe(SRC);
  const fixed = processDocument(doc, basename(SRC));
  writeFileSync(DST, JSON.stringify(fixed, null, 2), "utf-8");
  console.log(`✓ сохранено`);
  printReport();
  printDropped();
} catch (e) { console.error(`✗ ${e.message}`); process.exit(1); }