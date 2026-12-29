<div dir="rtl">

# بروکا · هسته‌های فروم و بلاگ و بروکاور

[راهنمای نصب](docs/ecosystem.md) · [ورود یکپارچه](docs/identity.md) · [مسنجر](docs/messenger.md) · [امنیت](SECURITY.md) · [مجوز MIT](LICENSE)

بروکا مجموعه‌ای متن‌باز برای میزبانی انجمن، وبلاگ و پیام‌رسان با Go و PostgreSQL است. هر سه سرویس مستقل اجرا می‌شوند. می‌توانید بلاگ را روی دامنهٔ جدا یا زیرمسیر ‎/blog‎ به فروم متصل کنید. مسنجر داخلی از همان حساب و نشست فروم استفاده می‌کند. [مسنجر مستقل](docs/messenger.md) می‌تواند پایگاه اختصاصی داشته باشد یا در محدودهٔ اعتماد فروم به پایگاه آن متصل شود.

**نصب تازه خالی است.** هیچ حساب پیش‌ساخته، دسته، اتاق، موضوع، پیام، مقاله یا آمار فعالیتی وجود ندارد. مهاجرت‌ها ساختار پایگاه، تنظیمات ضروری و گزینه‌های واکنش را آماده می‌کنند. مدیر، نام سایت، زبان، تقویم، لوگو، فاوآیکون و قالب پیش‌فرض را تعیین می‌کند. هر کاربر می‌تواند در ‎/display‎ قالب کلاسیک یا مدرن را انتخاب کند و به پیش‌فرض سایت برگردد.

## ساختار نسخهٔ ۱۵

[راهنمای ارتقا، فهرست محلی انتشار و امکانات نسخهٔ ۱۵](docs/release-15.md)

[معماری و ارتقا](docs/architecture.md) · [هستهٔ فروم](https://github.com/Broka-org/Broka-Forum) · [هستهٔ بلاگ](https://github.com/Broka-org/Broka-Blog) · [بروکاور](https://github.com/Broka-org/Brokaver) · [افزونه‌ها](https://github.com/Broka-org/Broka-Plugins) · [قالب‌ها](https://github.com/Broka-org/Broka-Styles)

این مخزن برای توزیع یکپارچه و سازگاری با نصب‌های فعلی استفاده می‌شود. مخزن‌های مستقل هر محصول نیز بدون دریافت محصولات دیگر ساخته می‌شوند. نسخهٔ مبنای هر مؤلفه در [فهرست نسخه‌ها](components.json) ثبت شده است.

## نصب گرافیکی و مدیریت

برای نصب آنلاین، [نصب‌کنندهٔ لینوکس amd64](https://github.com/Broka-org/Broka/releases/latest/download/broka-setup-linux-amd64) را از [انتشار رسمی](https://github.com/Broka-org/Broka/releases/latest) دریافت و اصالت آن را بررسی کنید. به آن مجوز اجرا بدهید. مبدأ پیش‌فرض `Broka-org/Broka` است. مجموعهٔ دلخواه را انتخاب کنید. «فقط هسته» بدون فایل ظاهر و قابلیت‌های افزوده اجرا می‌شود. نصب قالب از پیشخوان در هر زمان ممکن است.


[نصب روی سرور و ارتقا از GitHub](docs/distribution.md) · [پخش‌کننده، آهنگ و CDN](docs/media-storage.md) · [پژوهش و رضایت در بروکالب](docs/lab.md)

پیشخوان فروم در ‎/admin‎ است. برای انتخاب یا ارتقای بسته‌ها به ‎/admin?section=extensions‎ و در بلاگ به ‎/extensions‎ بروید. هشت قالب و ۳۵ افزونه در [مخزن بسته‌های مستقل](https://github.com/Broka-org/Broka-Packages) نگهداری می‌شوند. مدیریت رسانه با نصب افزونهٔ پخش‌کننده فعال می‌شود. امکانات حریم خصوصی در ‎/privacy‎ و مدیریت کتابخانهٔ شخصی در ‎/sound‎ هستند. فهرست کامل مسیرهای مدیریت در منوی کنار پیشخوان و در موبایل در منوی اصلی قرار دارد.

کد [کلاینت مسنجر](https://github.com/Broka-org/Broka-Messenger-Client) عمومی است. اپراتورها لَب و سرویس مسنجر را از مخزن‌های خصوصی اجرا می‌کنند. [راهنمای اتصال مسنجر](docs/messenger.md) و [اجرای افزونه‌ها](docs/runtime.md) را ببینید.

</div>

```bash
./bin/broka-setup -root "$HOME/broka-data" -source "$(cd ../release && pwd)"
```

<div dir="rtl">

## شروع فروم با Docker Compose

دستورها را از ریشهٔ پروژه در Bash اجرا کنید. روی نصب موجود نام پروژه، فایل محیطی، کلید MFA و داده‌های PostgreSQL را حفظ کنید. دامنهٔ عملیاتی باید HTTPS باشد. تنظیمات زیر فقط روی میزبان محلی گوش می‌دهند.

</div>

```bash
umask 077
if [ ! -e .env ]; then
  printf 'BROKA_CATALOG=https://github.com/Broka-org/Broka/releases/latest/download\nPOSTGRES_PASSWORD=%s\nBASE_URL=http://localhost:3000\nBROKA_MFA_KEY=%s\n' \
    "$(openssl rand -hex 32)" "$(openssl rand -hex 32)" > .env
fi
docker compose up -d --build
docker compose ps
curl -fsS --retry 8 --retry-connrefused --retry-delay 2 http://localhost:3000/healthz
```

<div dir="rtl">

برای ایجاد اولین مدیر، ابتدا مطمئن شوید که سرویس آماده است. ایمیل و نام مدیر را هنگام اجرا وارد کنید. از گذرواژهٔ قوی و منحصربه‌فرد استفاده کنید. دستور ساخت مدیر را برای حساب موجود تکرار نکنید.

</div>

```bash
read -r -p 'Admin email > ' BROKA_EMAIL
read -r -p 'Admin name > ' BROKA_NAME
read -r -s -p 'Admin password > ' BROKA_PASSWORD
export BROKA_EMAIL BROKA_NAME BROKA_PASSWORD
docker compose exec -T -e BROKA_EMAIL -e BROKA_NAME -e BROKA_PASSWORD forum /broka admin
unset BROKA_EMAIL BROKA_NAME BROKA_PASSWORD
```

<div dir="rtl">

## آماده‌سازی اولین محتوا

۱. پس از [ورود](http://localhost:3000/login)، اولین انجمن را در [مدیریت دسته‌ها](http://localhost:3000/admin?section=categories) با عنوان و سطح دسترسی دلخواه ایجاد کنید. برای ارسال پست عمومی، یک دستهٔ عمومی قابل نوشتن لازم است.

۲. در [استودیو](http://localhost:3000/admin?section=studio) هویت بصری سایت را تنظیم کنید. برای چت، یک اتاق بسازید و محدودهٔ دسترسی را مشخص کنید. ارسال پیام متنی جدید به فعال‌سازی کلید در مرورگر نیاز دارد. پیش از استفاده [راهنمای کلیدها و محدودیت‌های رمزگذاری](docs/messenger.md) را بخوانید.

۳. برای نصب جداگانه یا مشترک بلاگ، [راهنمای اکوسیستم](docs/ecosystem.md) را دنبال کنید. در تحریریه اولین نوشته را منتشر کنید. اتصال مقاله‌ها و ورود یکپارچه تنظیمات و کلیدهای مستقلی دارند. پیش از فعال‌سازی اتصال مقاله، دستهٔ مقصد را تعیین کنید.

## اجرای مستقیم و بستهٔ آماده

برای ساخت از Go 1.26 و برای اجرا از PostgreSQL با امکان نصب pg_trgm استفاده کنید. دستور ‎make check build‎ پنج برنامهٔ broka، blog، convert، broka-sign و broka-setup را در bin می‌سازد. broka-sign در این مخزن ابزار آفلاین بررسی و امضای انتشار است. برای نصب و مدیریت از broka-setup (بروکاور) استفاده کنید.

در اجرای مستقیم، DATABASE_URL، BASE_URL و LISTEN را برای فروم از محیط بگیرید. برای فعال‌سازی ورود دومرحله‌ای BROKA_MFA_KEY و برای بسته‌های زبانی BROKA_LANG_DIR را تنظیم کنید. پس از ‎bin/broka migrate‎، با متغیرهای موقت مدیر ‎bin/broka admin‎ را اجرا کنید و متغیرهای مدیر را پیش از ‎bin/broka serve‎ از محیط بردارید. برای هر بلاگ مستقل پایگاه جداگانه در نظر بگیرید.

## ارتقا

تغییرات نصب خالی فقط روی پایگاه تازه اعمال می‌شود. اجرای مجدد مهاجرت‌ها داده‌های نصب موجود را پاک نمی‌کند. ابتدا هسته را به نسخهٔ ۱۵ ارتقا دهید و سپس بسته‌های جدید را دریافت کنید. پیش از بازکردن پیام‌ها، افزونهٔ مسنجر فروم را هم به‌روز کنید. پیش از ارتقا، پشتیبان بگیرید و [روش بازیابی](docs/operations.md) را روی پایگاه جدا بررسی کنید. همهٔ پردازه‌های قدیمی فروم را پیش از بازگشایی ترافیک متوقف کنید تا نتوانند پیام ساده ثبت کنند.

| محل | کار قابل انجام |
|---|---|
| /display | زبان، تقویم، منطقهٔ زمانی و ظاهر اختصاصی |
| /messenger و /rooms و /chat | پیام مستقیم، گروه خصوصی و اتاق‌های چت با کنترل دسترسی |
| /admin?section=studio | کنترل نام، لوگو، فاوآیکون، بنر، قالب، چت و اتصال بلاگ |
| /admin?section=studio#identity و /blog/studio#identity | آزمون ارتباط، سیاست ورود، مدیریت حساب‌ها و همگام‌سازی. در بلاگ مستقل از /studio#identity استفاده کنید |
| /security | راه‌اندازی رمزساز و دریافت کد بازیابی، لغو نشست‌ها، اتصال اختیاری هویت، ایمیل و Push |
| /account و /rooms | تصویر شخصی، فیلدهای عمومی، امضا، حریم خصوصی، خلاصهٔ هفتگی اختیاری و مکالمه‌های گروهی |
| /new و /activity | مقاله، پرسش، پیشنهاد، رأی، منشن، کشف محتوای تازه و دنبال‌شده‌ها، جستجوهای ذخیره‌شده |
| /gallery و /library | گالری، نسخه‌های منابع متنی و PDF همراه نقد و امتیاز. نویسنده فایل را از بخش منابع گفتگو منتشر می‌کند |
| /admin | صف تأیید و گزارش، مدیریت دسته‌جمعی، اخطار، مسدودسازی، پاک‌سازی قابل‌بازگشت، واکنش و پوسته |
| /admin?section=teams و /upgrades | گروه‌های دائمی یا مدت‌دار، دسترسی ارثی به زیرانجمن‌ها و فروش اختیاری دسترسی |
| /admin?section=settings | الگوی نمایش، واردکردن تنظیمات پوسته، فیلد پروفایل، پرسش ثبت‌نام، تبلیغ و سیاست انتشار |

خدمات بیرونی بدون تنظیم مشخصات فعال نمی‌شوند. نصب PWA و اعلان مرورگر به قابلیت‌های دستگاه و بستر امن وابسته‌اند.

## امکانات

جدول زیر قابلیت‌های مجموعهٔ کامل را نشان می‌دهد. [راهنمای نصب و حذف بسته‌ها](docs/distribution.md) مرزهای هسته و امکانات اختیاری را شرح می‌دهد.

| بخش | قابلیت‌های پیاده‌شده |
|---|---|
| انجمن | دسته‌های عمومی، اعضا و مدیران، بایگانی، برچسب، فیلتر زمان، جستجوی عنوان و متن، محبوب، بی‌پاسخ، حل‌شده |
| محتوا | ویرایشگر Markdown، پیش‌نمایش، پیش‌نویس محلی، پیشنهاد عنوان‌های مشابه، نقل قول، تصویر، نظرسنجی، پاسخ پذیرفته‌شده، ویرایش و تاریخچه |
| اعضا | پروفایل، پیام خصوصی، پسند، دنبال‌کردن و اعلان، نشان‌کردن، اولین پاسخ جدید، امتیاز مشارکت و پوستهٔ روشن و تیره |
| مدیریت | مدیریت دسترسی اعضا، مسدودسازی، قفل، انتقال، سنجاق، مخفی‌سازی و بازیابی، گزارش تخلف، لاگ اقدامات، وضعیت ثبت‌نام، حالت خواندنی، اطلاعیه |
| توسعه | API نسخه‌دار، افزونهٔ بیرونی با وب‌هوک امضاشده، Telegram و Discord، صف تلاش مجدد، ابزار تبدیل MySQL و JSONL |
| کشف محتوا | HTML سرور، canonical، Open Graph، دادهٔ ساختاریافته DiscussionForumPosting، QAPage و Article، نقشهٔ سایت بخش‌بندی‌شده، robots.txt و RSS |

## راهنماها

- [انتقال از XenForo، phpBB و JSONL](docs/migration.md)
- [افزونه‌ها، API، بات‌ها و ایمیل](docs/integrations.md)
- [بهره‌برداری و پشتیبان‌گیری](docs/operations.md)
- [منابع و مجوزهای فایل‌های همراه](docs/credits.md)
- [مشارکت در توسعه](CONTRIBUTING.md)

</div>

## English quick start

The [independent package repository](https://github.com/Broka-org/Broka-Packages) supplies eight themes and 35 plugins. Choose a preset in the loopback installer or set `BROKA_CATALOG=https://github.com/Broka-org/Broka/releases/latest/download`. Open `/admin?section=extensions` in Forum or `/extensions` in Blog, check the catalog and install the desired packages. A bare core renders plain HTML. For upgrades from v11, select your packages again after migrating the service.


Build with Go 1.26 using `make check build`. Set DATABASE_URL, BASE_URL and LISTEN for Forum. Configure BROKA_BLOG_DSN and BROKA_BLOG_URL for Blog. Keep separate PostgreSQL databases. Set BROKA_MESSENGER_URL to the managed Messenger origin for the optional link.

Run the selected executable with `migrate`, then `admin` with temporary BROKA_NAME, BROKA_EMAIL and BROKA_PASSWORD variables. Remove those variables before starting `serve`. Default ports are 3000 and 3001. See the [deployment guide](docs/architecture.md).
