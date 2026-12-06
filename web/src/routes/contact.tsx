import { createFileRoute, Link } from '@tanstack/react-router'
import { ArrowUpRight, AtSign, Mail } from 'lucide-react'

export const Route = createFileRoute('/contact')({ component: Contact })

const INSTAGRAM = 'https://instagram.com/soulvuna'
const EMAIL = 'halo@solvun.asia'

function Contact() {
  return (
    <main className='mx-auto max-w-5xl px-4 py-12 lg:py-16'>
      <p className='text-muted-foreground text-[9px] tracking-[0.18em] uppercase'>
        Solvun — After Hours
      </p>
      <h1 className='font-editorial mt-3 text-4xl uppercase sm:text-5xl'>
        Contact us
      </h1>
      <p className='text-muted-foreground mt-4 max-w-xl text-sm leading-relaxed'>
        Questions about an order, a size, or a return? Message us and include
        your order number or the email used at checkout so we can find it
        faster.
      </p>

      <div className='mt-10 grid gap-4 sm:grid-cols-2'>
        <a
          href={INSTAGRAM}
          target='_blank'
          rel='noreferrer'
          className='group border-foreground/15 hover:border-foreground/40 rounded-2xl border p-6 transition-colors'
        >
          <span className='flex items-center justify-between'>
            <AtSign className='size-5' />
            <ArrowUpRight className='text-muted-foreground group-hover:text-foreground size-4 transition-colors' />
          </span>
          <p className='mt-6 text-[10px] tracking-[0.16em] uppercase'>
            Instagram
          </p>
          <p className='font-editorial mt-1 text-2xl'>@soulvuna</p>
          <p className='text-muted-foreground mt-2 text-xs'>
            Direct messages — the fastest way to reach us.
          </p>
        </a>

        <a
          href={`mailto:${EMAIL}`}
          className='group border-foreground/15 hover:border-foreground/40 rounded-2xl border p-6 transition-colors'
        >
          <span className='flex items-center justify-between'>
            <Mail className='size-5' />
            <ArrowUpRight className='text-muted-foreground group-hover:text-foreground size-4 transition-colors' />
          </span>
          <p className='mt-6 text-[10px] tracking-[0.16em] uppercase'>Email</p>
          <p className='font-editorial mt-1 text-2xl break-all'>{EMAIL}</p>
          <p className='text-muted-foreground mt-2 text-xs'>
            Receipts, tracking, and order changes.
          </p>
        </a>
      </div>

      <section className='border-foreground/10 mt-10 rounded-2xl border p-6'>
        <h2 className='text-[10px] tracking-[0.16em] uppercase'>
          Order help
        </h2>
        <ul className='text-muted-foreground mt-3 space-y-2 text-sm'>
          <li>
            Check your receipt email first — it carries the order number and
            tracking link.
          </li>
          <li>
            You can also open{' '}
            <a href='/track' className='underline underline-offset-4'>
              Track order
            </a>{' '}
            and paste the order number.
          </li>
          <li>
            Unpaid orders expire automatically, so the stock is released for
            other customers.
          </li>
        </ul>
      </section>

      <div className='mt-10'>
        <Link
          to='/shop'
          className='text-[10px] tracking-[0.16em] uppercase underline underline-offset-8 hover:no-underline'
        >
          Back to shop
        </Link>
      </div>
    </main>
  )
}
