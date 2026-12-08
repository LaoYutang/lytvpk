export const OVERVIEW_GROUPS = [
  {
    id: "core",
    title: "核心数据",
    metrics: [
      ["playtime_seconds", "游戏内累计时长", "小时"],
      ["games_played", "游戏场次", "场"],
      ["finales_survived", "幸存结局", "次"],
      ["infected_killed", "感染者击杀", "次"],
    ],
  },
  {
    id: "items",
    title: "道具使用",
    detailTitle: "道具使用与分享",
    metrics: [
      ["first_aid_kits_used", "急救包使用"],
      ["first_aid_kits_shared", "急救包分享"],
      ["pills_used", "止痛药使用"],
      ["pills_shared", "止痛药分享"],
      ["adrenaline_used", "肾上腺素使用"],
      ["adrenaline_shared", "肾上腺素分享"],
      ["defibrillators_used", "除颤器使用"],
    ],
  },
  {
    id: "team",
    title: "团队协作",
    detailTitle: "队友互助",
    metrics: [
      ["teammates_revived", "扶起队友"],
      ["teammates_protected", "保护队友"],
      ["times_revived", "被扶起"],
      ["times_protected", "被保护"],
      ["friendly_fire_damage", "友军伤害"],
    ],
  },
];

export const WEAPON_METRICS = [
  ["accuracy_percent", "命中率"],
  ["headshot_rate_percent", "爆头率"],
  ["shots", "攻击次数"],
  ["hits", "命中"],
  ["kills", "击杀"],
  ["headshots", "爆头"],
  ["damage", "伤害"],
];

// Both tables use the same order and preserve the identity of every Bridge key.
const WEAPONS = new Map([
  ["smg", "乌兹"],
  ["smg_silenced", "消音"],
  ["smg_mp5", "MP5"],
  ["pumpshotgun", "木喷"],
  ["shotgun_chrome", "铁喷"],
  ["pistol", "小手枪"],
  ["pistol_magnum", "马格南"],
  ["autoshotgun", "一代连喷"],
  ["shotgun_spas", "二代连喷"],
  ["rifle", "M16"],
  ["rifle_ak47", "AK47"],
  ["rifle_desert", "三连发"],
  ["rifle_sg552", "sg552"],
  ["hunting_rifle", "猎枪"],
  ["sniper_scout", "鸟狙"],
  ["sniper_military", "军狙"],
  ["sniper_awp", "大狙"],
  ["rifle_m60", "M60"],
  ["grenade_launcher", "榴弹"],
  ["machinegun", "固定机枪"],
  ["knife", "匕首"],
  ["machete", "砍刀"],
  ["katana", "武士刀"],
  ["tonfa", "警棍"],
  ["crowbar", "撬棍"],
  ["frying_pan", "平底锅"],
  ["baseball_bat", "棒球棍"],
  ["cricket_bat", "板球拍"],
  ["golfclub", "高尔夫球杆"],
  ["electric_guitar", "吉他"],
  ["shovel", "铁铲"],
  ["pitchfork", "草叉"],
  ["fireaxe", "消防斧"],
  ["chainsaw", "电锯"],
  ["melee", "通用近战"],
  ["pipe_bomb", "土制炸弹"],
  ["molotov", "燃烧瓶"],
  ["vomitjar", "胆汁"],
]);

const numberFormat = new Intl.NumberFormat("zh-CN");
const hoursFormat = new Intl.NumberFormat("zh-CN", {
  minimumFractionDigits: 1,
  maximumFractionDigits: 1,
});

export function metricValue(value) {
  return Number.isFinite(value) ? value : null;
}

export function overviewValue(account, key) {
  const game = account.game;
  return metricValue(key === "playtime_seconds" ? game?.playtime_seconds : game?.overview?.[key]);
}

export function weaponValue(account, id, key) {
  const weapons = account.game?.weapons;
  return metricValue(weapons && Object.hasOwn(weapons, id) ? weapons[id]?.[key] : null);
}

export function weaponRows(accounts) {
  const ids = new Set(accounts.flatMap(({ game }) => Object.keys(game?.weapons || {})));
  const rows = [];
  for (const [id, label] of WEAPONS) {
    if (ids.delete(id)) rows.push({ id, label, usesWeaponId: false });
  }
  for (const id of [...ids].sort()) rows.push({ id, label: id, usesWeaponId: true });
  return rows;
}

export function formatMetric(key, value) {
  if (value === null) return "—";
  if (key === "playtime_seconds") return hoursFormat.format(value / 3600);
  const formatted = numberFormat.format(value);
  return key === "accuracy_percent" || key === "headshot_rate_percent" ? `${formatted}%` : formatted;
}
