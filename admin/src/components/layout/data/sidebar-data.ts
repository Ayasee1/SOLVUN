import {
  BarChart3,
  Bell,
  FlaskConical,
  Command,
  LayoutDashboard,
  MessagesSquare,
  Monitor,
  Package,
  Palette,
  Settings,
  ShoppingCart,
  Tags,
  UserCog,
  Wrench,
} from 'lucide-react'
import { type SidebarData } from '../types'

export const sidebarData: SidebarData = {
  user: {
    name: 'Admin',
    email: 'admin@store.local',
    avatar: '/avatars/shadcn.jpg',
  },
  teams: [
    {
      name: 'Golearn Store',
      logo: Command,
      plan: 'Store admin',
    },
  ],
  navGroups: [
    {
      title: 'General',
      items: [
        {
          title: 'Dashboard',
          url: '/',
          icon: LayoutDashboard,
        },
        {
          title: 'Orders',
          url: '/orders',
          icon: ShoppingCart,
        },
        {
          title: 'Insights',
          url: '/analytics',
          icon: BarChart3,
        },
        {
          title: 'Experiments',
          url: '/experiments',
          icon: FlaskConical,
        },
        {
          title: 'Products',
          url: '/products',
          icon: Package,
        },
        {
          title: 'Categories',
          url: '/categories',
          icon: Tags,
        },
        {
          title: 'Chats',
          url: '/chats',
          icon: MessagesSquare,
        },
      ],
    },
    {
      title: 'Other',
      items: [
        {
          title: 'Settings',
          icon: Settings,
          items: [
            {
              title: 'Profile',
              url: '/settings',
              icon: UserCog,
            },
            {
              title: 'Account',
              url: '/settings/account',
              icon: Wrench,
            },
            {
              title: 'Appearance',
              url: '/settings/appearance',
              icon: Palette,
            },
            {
              title: 'Notifications',
              url: '/settings/notifications',
              icon: Bell,
            },
            {
              title: 'Display',
              url: '/settings/display',
              icon: Monitor,
            },
          ],
        },
      ],
    },
  ],
}
