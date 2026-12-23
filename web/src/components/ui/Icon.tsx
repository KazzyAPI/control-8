import type { SvgIconProps } from '@mui/material/SvgIcon'
import Add from '@mui/icons-material/Add'
import Autorenew from '@mui/icons-material/Autorenew'
import BoltOutlined from '@mui/icons-material/BoltOutlined'
import Check from '@mui/icons-material/Check'
import CheckCircleOutlined from '@mui/icons-material/CheckCircleOutlined'
import Close from '@mui/icons-material/Close'
import ContentCopyOutlined from '@mui/icons-material/ContentCopyOutlined'
import DarkModeOutlined from '@mui/icons-material/DarkModeOutlined'
import DeleteOutlined from '@mui/icons-material/DeleteOutlined'
import DescriptionOutlined from '@mui/icons-material/DescriptionOutlined'
import DnsOutlined from '@mui/icons-material/DnsOutlined'
import FolderOutlined from '@mui/icons-material/FolderOutlined'
import FormatListBulleted from '@mui/icons-material/FormatListBulleted'
import GroupsOutlined from '@mui/icons-material/GroupsOutlined'
import InboxOutlined from '@mui/icons-material/InboxOutlined'
import LayersOutlined from '@mui/icons-material/LayersOutlined'
import LightModeOutlined from '@mui/icons-material/LightModeOutlined'
import LockOutlined from '@mui/icons-material/LockOutlined'
import Menu from '@mui/icons-material/Menu'
import MoreVert from '@mui/icons-material/MoreVert'
import OpenInNew from '@mui/icons-material/OpenInNew'
import Pause from '@mui/icons-material/Pause'
import PersonOutlined from '@mui/icons-material/PersonOutlined'
import PlayArrow from '@mui/icons-material/PlayArrow'
import RocketLaunchOutlined from '@mui/icons-material/RocketLaunchOutlined'
import Search from '@mui/icons-material/Search'
import TuneOutlined from '@mui/icons-material/TuneOutlined'
import VerifiedUserOutlined from '@mui/icons-material/VerifiedUserOutlined'
import ViewInArOutlined from '@mui/icons-material/ViewInArOutlined'
import VpnKeyOutlined from '@mui/icons-material/VpnKeyOutlined'
import WarningAmberOutlined from '@mui/icons-material/WarningAmberOutlined'

/** The one icon for each thing the UI talks about. */
const ICONS = {
  add: Add,
  app: ViewInArOutlined,
  approve: Check,
  approvals: CheckCircleOutlined,
  audit: FormatListBulleted,
  close: Close,
  cluster: DnsOutlined,
  copy: ContentCopyOutlined,
  dark: DarkModeOutlined,
  delete: DeleteOutlined,
  deploy: RocketLaunchOutlined,
  document: DescriptionOutlined,
  external: OpenInNew,
  inbox: InboxOutlined,
  key: VpnKeyOutlined,
  layers: LayersOutlined,
  light: LightModeOutlined,
  lock: LockOutlined,
  menu: Menu,
  more: MoreVert,
  pause: Pause,
  person: PersonOutlined,
  play: PlayArrow,
  product: FolderOutlined,
  rollback: Autorenew,
  search: Search,
  settings: TuneOutlined,
  setup: BoltOutlined,
  shield: VerifiedUserOutlined,
  team: GroupsOutlined,
  warning: WarningAmberOutlined,
} as const

export type IconName = keyof typeof ICONS

/** An icon. It is decoration: the text next to it or the control around it carries the name. */
export function Icon({ name, ...props }: { name: IconName } & Pick<SvgIconProps, 'color' | 'fontSize'>) {
  const Svg = ICONS[name]
  return <Svg fontSize="small" {...props} />
}
