<div dir="rtl">

# بروکا · جامعه، گفتگو و نشر شخصی

بروکا با Go و PostgreSQL ساخته شده است. اعضا می‌توانند گفتگو کنند، روی پروفایل خود بنویسند، استوری به اشتراک بگذارند و افراد و گفتگوها را دنبال کنند. کنترل مخاطب، میز مدیریت و پشتیبانی در هسته فراهم شده است. پیام‌های رمزگذاری‌شده، بازی‌ها، تماس، ضبط رسانه، فرمول، پیام ناشناس و جلوه‌های مناسبتی را جداگانه نصب کنید.

[ادغام مستقل و نتایج بار نسخهٔ ۲۰](docs/release-20.md) · [راه‌اندازی بروکا ۱۹](docs/release-19.md) · [هوش مصنوعی و نشان‌ها در بروکا ۱۸](docs/release-18.md) · [راهنمای نسخهٔ ۱۷](docs/release-17.md) · [نصب و ارتقا](docs/distribution.md) · [مهاجرت داده‌ها](docs/migration.md) · [امنیت](SECURITY.md)

## نصب گرافیکی

[بروکاور مستقل](https://raw.githubusercontent.com/Broka-org/Broka-Packages/signed/installer/brokaver-linux-amd64) را برای لینوکس x86-64 دریافت کنید. [نسخهٔ امضاشده و راهنمای آفلاین](https://github.com/Broka-org/Broka-Packages/tree/signed) هم در دسترس است. به PostgreSQL خالی و حساب دارای مجوز ساخت طرحواره نیاز دارید. درگاه پیش‌فرض پنل محلی ۷۱۳۹ است. برای دسترسی از راه دور از تونل SSH استفاده کنید. کد مدیریت در ترمینال همان فرآیند نمایش داده می‌شود. حساب مدیر اصلی را در فرم نصب تعریف کنید.

</div>

```sh
printf '%s  %s\n' 'b10a33282f32a9944b8dd0ca5619bd13af1dcdbe31e6e677d880ab053d251dea' brokaver-linux-amd64 | sha256sum -c - &&
chmod 700 brokaver-linux-amd64 &&
./brokaver-linux-amd64 -root "$HOME/broka-data"
```

<div dir="rtl">

برای استفاده از پنل، روی سرور به [نشانی محلی](http://127.0.0.1:7139/) بروید. سرویس را در پنل شروع کنید. اولین بخش گفتگو را در `/admin` بسازید. قالب‌ها و بسته‌ها در بروکاور و `/admin?section=extensions` در دسترس‌اند. انتخاب پیش‌نیازها و تأیید ارتقا در همین مسیر انجام می‌شود. پیش از هر ارتقا پشتیبان قابل بازیابی بگیرید.

## شروع بروکا با Docker Compose

دستورها را از ریشهٔ پروژه در Bash اجرا کنید. روی نصب موجود نام پروژه، فایل محیطی، کلید MFA و داده‌های PostgreSQL را حفظ کنید. دامنهٔ عملیاتی باید HTTPS باشد. تنظیمات زیر فقط روی میزبان محلی گوش می‌دهند.

</div>

```bash
umask 077
if [ ! -e .env ]; then
  printf 'BROKA_CATALOG=https://raw.githubusercontent.com/Broka-org/Broka-Packages/signed/linux-amd64\nPOSTGRES_PASSWORD=%s\nBASE_URL=http://localhost:3000\nBROKA_MFA_KEY=%s\n' \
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
docker compose exec -T -e BROKA_EMAIL -e BROKA_NAME -e BROKA_PASSWORD broka /broka admin
unset BROKA_EMAIL BROKA_NAME BROKA_PASSWORD
```

<div dir="rtl">


## مستندات

- [اجزا و مخزن‌ها](docs/architecture.md) و [عملیات و پشتیبان‌گیری](docs/operations.md)
- [پیام خصوصی، گروه و چت زنده](docs/release-19.md) و [رسانه و ذخیره‌سازی](docs/media-storage.md)
- [رابط‌های محلی و ایمیل](docs/integrations.md) و [اجرای افزونه‌ها](docs/runtime.md)
- [راهنمای آزمایشگاه](docs/lab.md)، [منابع](docs/credits.md) و [مجوزها](THIRD_PARTY_NOTICES.md)

</div>

## Build from source

Use Go 1.26 and PostgreSQL. Run `make check build`, configure `DATABASE_URL`, `BASE_URL` and `LISTEN`, then run `bin/broka migrate`. To provision a fresh local installation, supply `BROKA_NAME`, `BROKA_EMAIL` and `BROKA_PASSWORD` only to `bin/broka admin`. Configure an independent 32-byte random `BROKA_MFA_KEY` in hexadecimal. Run `bin/broka serve` behind HTTPS. Run the optional worker with its own process supervisor.

The [Brokaver](https://github.com/Broka-org/Brokaver) installer verifies releases from [Broka](https://github.com/Broka-org/Broka/releases) and [Broka Packages](https://github.com/Broka-org/Broka-Packages/releases). Broka 20 supports 55 optional plugins and eight themes. Encrypted private messages, groups and live rooms share the site account, session, administration and PostgreSQL store. Install the conversations plugin during setup or later. No second host or separate sign-in is required. Read the [merge and upgrade guide](docs/release-20.md) and [security boundaries](SECURITY.md) before deployment.
